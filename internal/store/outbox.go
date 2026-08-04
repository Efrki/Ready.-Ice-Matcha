package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Топики фоновых задач. Называем событием, а не действием: на «заказ
// создан» сегодня отправляется письмо, а завтра может добавиться СМС —
// и производителю события об этом знать незачем.
const (
	TopicOrderCreated  = "order.created"
	TopicStaffInvited  = "staff.invited"
	TopicTicketReplied = "ticket.replied"
)

// Полезная нагрузка задач. Структуры живут здесь, а не в воркере:
// producer и consumer должны читать один и тот же формат, и лучше
// пусть его описывает одно место.
//
// Где можно — кладём только идентификатор, а данные воркер перечитает
// из базы: письмо уйдёт с актуальным содержимым, а не с копией,
// снятой в момент постановки задачи.
type (
	OrderCreatedPayload struct {
		OrderID int64 `json:"order_id"`
	}
	TicketRepliedPayload struct {
		TicketID int64 `json:"ticket_id"`
	}

	// StaffInvitedPayload — исключение из правила выше: токен приглашения
	// в базе хранится только хэшем, восстановить его позже невозможно,
	// поэтому открытый токен приходится нести в задаче. Живёт он там
	// недолго — MarkOutboxSent стирает payload после отправки.
	StaffInvitedPayload struct {
		Email string `json:"email"`
		Role  string `json:"role"`
		Token string `json:"token"`
	}
)

// OutboxTask — задача, взятая воркером в работу.
type OutboxTask struct {
	ID       int64
	Topic    string
	Payload  []byte
	Attempts int // включая текущую попытку
}

const (
	// outboxMaxAttempts — после стольких неудач задача уходит в «мёртвые»
	// и воркер её больше не трогает. Иначе сломанный адрес получателя
	// будет вечно крутиться в очереди и мешать живым задачам.
	outboxMaxAttempts = 6

	// outboxLease — на столько задача исчезает из выдачи, как только
	// воркер её взял. Это страховка от падения: если процесс умрёт
	// посреди отправки, никто не отметит задачу ни отправленной,
	// ни упавшей — и она вернётся в очередь сама через это время.
	outboxLease = 5 * time.Minute
)

// retryDelay — пауза перед следующей попыткой: 1, 2, 4, 8, 16, 30 минут.
//
// Растёт вдвое, потому что причины неудач обычно временные и разной
// длительности: почтовый сервер моргнул на секунду или лежит полчаса.
// Долбиться в него раз в минуту бессмысленно и невежливо — за это
// провайдеры банят отправителя.
//
// Отдельная функция без базы — её видно и легко проверить тестом.
func retryDelay(attempts int) time.Duration {
	const (
		base     = time.Minute
		maxDelay = 30 * time.Minute
	)
	d := base
	for i := 1; i < attempts && d < maxDelay; i++ {
		d *= 2
	}
	if d > maxDelay {
		return maxDelay
	}
	return d
}

// enqueueOutbox ставит задачу внутри чужой транзакции — ради этого
// весь паттерн и затевался: задача коммитится вместе с заказом,
// и «заказ есть, а письма нет» стать не может.
func enqueueOutbox(ctx context.Context, tx *sql.Tx, topic string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO outbox (topic, payload) VALUES ($1, $2)`, topic, body)
	return err
}

// Enqueue ставит задачу отдельным запросом — для мест, где своей
// транзакции нет.
func (s *Store) Enqueue(ctx context.Context, topic string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO outbox (topic, payload) VALUES ($1, $2)`, topic, body)
	return err
}

// ClaimOutboxTasks забирает готовые задачи в работу.
//
// Взятие и выдача — один запрос, иначе два воркера прочитают одну
// строку и отправят два письма. FOR UPDATE SKIP LOCKED означает
// «эти строки мои, кто пришёл следом — пропускает их и берёт другие»:
// так несколько воркеров работают параллельно, не мешая друг другу.
func (s *Store) ClaimOutboxTasks(ctx context.Context, limit int) ([]OutboxTask, error) {
	const q = `
		UPDATE outbox
		SET attempts = attempts + 1,
		    run_after = now() + $2::interval
		WHERE id IN (
		    SELECT id FROM outbox
		    WHERE sent_at IS NULL AND failed_at IS NULL AND run_after <= now()
		    ORDER BY id
		    LIMIT $1
		    FOR UPDATE SKIP LOCKED
		)
		RETURNING id, topic, payload, attempts`
	rows, err := s.db.QueryContext(ctx, q, limit, outboxLease.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := []OutboxTask{}
	for rows.Next() {
		var t OutboxTask
		if err := rows.Scan(&t.ID, &t.Topic, &t.Payload, &t.Attempts); err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// MarkOutboxSent отмечает задачу выполненной и стирает payload.
//
// Стираем не ради места: в задаче приглашения лежит открытый токен,
// и держать его в базе после отправки — ровно то, чего мы избегали,
// когда хранили в staff_invites только хэш. Топик и время остаются,
// так что «письмо ушло» по журналу видно.
func (s *Store) MarkOutboxSent(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE outbox
		SET sent_at = now(), payload = '{}'::jsonb, last_error = NULL
		WHERE id = $1`, id)
	return err
}

// MarkOutboxFailed откладывает следующую попытку, а после
// outboxMaxAttempts признаёт задачу мёртвой.
func (s *Store) MarkOutboxFailed(ctx context.Context, id int64, attempts int, cause error) error {
	dead := attempts >= outboxMaxAttempts
	_, err := s.db.ExecContext(ctx, `
		UPDATE outbox
		SET run_after = now() + $2::interval,
		    last_error = $3,
		    failed_at = CASE WHEN $4 THEN now() ELSE NULL END
		WHERE id = $1`,
		id, retryDelay(attempts).String(), cause.Error(), dead)
	return err
}

// OutboxGaveUp — задачи, на которых воркер сдался. Их разбирает человек:
// пока их не видно в панели, смотреть надо запросом к таблице.
func (s *Store) OutboxGaveUp(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM outbox WHERE failed_at IS NOT NULL`).Scan(&n)
	return n, err
}

// DeleteOldOutbox чистит отправленные задачи. Без уборки таблица растёт
// вечно: каждое письмо — строка навсегда. Мёртвые задачи не трогаем,
// они ждут разбора.
func (s *Store) DeleteOldOutbox(ctx context.Context, olderThan time.Duration) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM outbox WHERE sent_at < now() - $1::interval`, olderThan.String())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
