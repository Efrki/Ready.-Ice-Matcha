package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Ticket struct {
	ID        int64     `json:"id"`
	OrderID   *int64    `json:"order_id,omitempty"`
	Subject   string    `json:"subject"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type TicketMessage struct {
	ID          int64     `json:"id"`
	Author      string    `json:"author"`
	FromSupport bool      `json:"from_support"`
	Body        string    `json:"body"`
	IsInternal  bool      `json:"is_internal"` // заметка для своих, клиенту не видна
	CreatedAt   time.Time `json:"created_at"`
}

// CreateTicket создаёт тикет вместе с первым сообщением — одной
// транзакцией: тикет без текста обращения не имеет смысла.
func (s *Store) CreateTicket(ctx context.Context, customerID int64, orderID *int64, subject, body string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO tickets (customer_id, order_id, subject)
		VALUES ($1, $2, $3) RETURNING id`,
		customerID, orderID, subject).Scan(&id)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO ticket_messages (ticket_id, author_id, body)
		VALUES ($1, $2, $3)`, id, customerID, body)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// TicketsByCustomer — тикеты пользователя, недавно обновлённые сверху.
func (s *Store) TicketsByCustomer(ctx context.Context, customerID int64) ([]Ticket, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, order_id, subject, status, created_at, updated_at
		FROM tickets WHERE customer_id = $1
		ORDER BY updated_at DESC`, customerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tickets := []Ticket{}
	for rows.Next() {
		var t Ticket
		if err := rows.Scan(&t.ID, &t.OrderID, &t.Subject, &t.Status, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		tickets = append(tickets, t)
	}
	return tickets, rows.Err()
}

// TicketMeta — владелец и статус тикета; для проверки прав доступа.
func (s *Store) TicketMeta(ctx context.Context, ticketID int64) (customerID int64, status string, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT customer_id, status FROM tickets WHERE id = $1`, ticketID).
		Scan(&customerID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return customerID, status, err
}

// TicketWithMessages — тикет целиком: шапка и переписка.
//
// includeInternal решает, попадут ли в выдачу внутренние заметки
// сотрудников. Фильтр стоит здесь, в SQL: если бы мы отдавали всё
// и прятали заметки на фронтенде, клиент прочитал бы их в ответе API.
func (s *Store) TicketWithMessages(ctx context.Context, ticketID int64, includeInternal bool) (Ticket, []TicketMessage, error) {
	var t Ticket
	err := s.db.QueryRowContext(ctx, `
		SELECT id, order_id, subject, status, created_at, updated_at
		FROM tickets WHERE id = $1`, ticketID).
		Scan(&t.ID, &t.OrderID, &t.Subject, &t.Status, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Ticket{}, nil, ErrNotFound
	}
	if err != nil {
		return Ticket{}, nil, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, u.name, u.role <> 'customer', m.body, m.is_internal, m.created_at
		FROM ticket_messages m
		JOIN users u ON u.id = m.author_id
		WHERE m.ticket_id = $1 AND ($2 OR NOT m.is_internal)
		ORDER BY m.created_at, m.id`, ticketID, includeInternal)
	if err != nil {
		return Ticket{}, nil, err
	}
	defer rows.Close()

	messages := []TicketMessage{}
	for rows.Next() {
		var m TicketMessage
		if err := rows.Scan(&m.ID, &m.Author, &m.FromSupport, &m.Body, &m.IsInternal, &m.CreatedAt); err != nil {
			return Ticket{}, nil, err
		}
		messages = append(messages, m)
	}
	return t, messages, rows.Err()
}

// AddTicketMessage добавляет ответ и поднимает updated_at тикета,
// чтобы он всплыл наверх в списках у клиента и поддержки.
// internal = true — внутренняя заметка, клиент её не увидит.
func (s *Store) AddTicketMessage(ctx context.Context, ticketID, authorID int64, body string, internal bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	_, err = tx.ExecContext(ctx, `
		INSERT INTO ticket_messages (ticket_id, author_id, body, is_internal)
		VALUES ($1, $2, $3, $4)`, ticketID, authorID, body, internal)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE tickets SET updated_at = now() WHERE id = $1`, ticketID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ------------------------------------------------------------
// Сторона поддержки
// ------------------------------------------------------------

// Статусы тикета — повторяют CHECK из миграции 00001.
const (
	TicketOpen       = "open"
	TicketInProgress = "in_progress"
	TicketResolved   = "resolved"
	TicketClosed     = "closed"
)

func IsTicketStatus(s string) bool {
	switch s {
	case TicketOpen, TicketInProgress, TicketResolved, TicketClosed:
		return true
	}
	return false
}

// StaffTicket — строка очереди поддержки: тикет плюс то, чего клиенту
// знать не нужно, а агенту нужно всегда: кто написал и кто ведёт.
type StaffTicket struct {
	Ticket
	CustomerName  string  `json:"customer_name"`
	CustomerEmail string  `json:"customer_email"`
	AssigneeID    *int64  `json:"assignee_id,omitempty"`
	AssigneeName  *string `json:"assignee_name,omitempty"`
	Messages      int     `json:"messages"`
}

// Фильтры очереди.
const (
	QueueFree = "free" // ничьи и незакрытые — то, что нужно разобрать
	QueueMine = "mine" // взятые мной
	QueueAll  = "all"  // всё, включая закрытые
)

// StaffTickets — очередь обращений.
//
// Один запрос вместо N+1: имя клиента, имя исполнителя и число сообщений
// приезжают джойнами, а не отдельным запросом на каждый тикет.
func (s *Store) StaffTickets(ctx context.Context, queue string, viewerID int64) ([]StaffTicket, error) {
	const q = `
		SELECT t.id, t.order_id, t.subject, t.status, t.created_at, t.updated_at,
		       c.name, c.email, t.assignee_id, a.name,
		       (SELECT count(*) FROM ticket_messages m WHERE m.ticket_id = t.id)
		FROM tickets t
		JOIN users c ON c.id = t.customer_id
		LEFT JOIN users a ON a.id = t.assignee_id
		WHERE CASE $1
		        WHEN 'free' THEN t.assignee_id IS NULL AND t.status IN ('open', 'in_progress')
		        WHEN 'mine' THEN t.assignee_id = $2
		        ELSE true
		      END
		ORDER BY t.updated_at DESC
		LIMIT 200`
	rows, err := s.db.QueryContext(ctx, q, queue, viewerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tickets := []StaffTicket{}
	for rows.Next() {
		var t StaffTicket
		err := rows.Scan(&t.ID, &t.OrderID, &t.Subject, &t.Status, &t.CreatedAt,
			&t.UpdatedAt, &t.CustomerName, &t.CustomerEmail,
			&t.AssigneeID, &t.AssigneeName, &t.Messages)
		if err != nil {
			return nil, err
		}
		tickets = append(tickets, t)
	}
	return tickets, rows.Err()
}

// AssignTicket назначает исполнителя (nil — снять с себя).
// Взятый в работу тикет автоматически переходит в in_progress:
// иначе агенты забывают менять статус руками и очередь врёт.
func (s *Store) AssignTicket(ctx context.Context, ticketID int64, assignee *int64) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE tickets
		SET assignee_id = $2,
		    status = CASE WHEN $2::bigint IS NOT NULL AND status = 'open'
		                  THEN 'in_progress' ELSE status END,
		    updated_at = now()
		WHERE id = $1`, ticketID, assignee)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetTicketStatus меняет статус обращения. Строгой машины переходов,
// как у заказа, здесь нет намеренно: переписка с человеком не бывает
// линейной — закрытый тикет иногда приходится открывать заново.
func (s *Store) SetTicketStatus(ctx context.Context, ticketID int64, status string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE tickets
		SET status = $2,
		    closed_at = CASE WHEN $2 = 'closed' THEN now() ELSE NULL END,
		    updated_at = now()
		WHERE id = $1`, ticketID, status)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// OrderBelongsTo проверяет, что заказ принадлежит пользователю:
// чужой номер заказа к тикету не привяжешь.
func (s *Store) OrderBelongsTo(ctx context.Context, orderID, customerID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM orders WHERE id = $1 AND customer_id = $2)`,
		orderID, customerID).Scan(&ok)
	return ok, err
}
