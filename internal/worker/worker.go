// Пакет worker — фоновая работа: разбор очереди задач и дела по расписанию.
//
// Живёт в том же процессе, что и сервер, отдельной горутиной. Отдельный
// демон понадобится, когда задач станет много или их захочется масштабировать
// независимо от сайта; для двух писем в день это была бы лишняя сущность,
// которую надо разворачивать и следить, что она жива.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"readyice/internal/mail"
	"readyice/internal/store"
)

const (
	// taskInterval — как часто заглядываем в очередь. Письмо, ушедшее
	// через десять секунд после заказа, никого не расстроит, а опрос
	// базы раз в секунду — пустая нагрузка на неё.
	taskInterval = 10 * time.Second
	// batchSize — сколько задач берём за раз.
	batchSize = 20

	// scheduleInterval — как часто выполняются дела по расписанию.
	// Все они меряются часами и днями, поэтому точность не нужна.
	scheduleInterval = 10 * time.Minute

	// unpaidTTL — через сколько отменяем заказ, не дождавшийся оплаты.
	// Два часа: человек мог отойти и вернуться, но резервировать под
	// него товар сутками нельзя.
	unpaidTTL = 2 * time.Hour
	// resolvedSilence — сколько «решённое» обращение ждёт возражений
	// клиента, прежде чем закрыться само.
	resolvedSilence = 3 * 24 * time.Hour
	// outboxKeep — сколько храним отправленные задачи. Это журнал
	// «письмо ушло», он нужен для разбора жалоб, но не навсегда.
	outboxKeep = 30 * 24 * time.Hour
)

type Worker struct {
	store   *store.Store
	mail    mail.Sender
	siteURL string // полный адрес сайта — для ссылок в письмах
}

func New(st *store.Store, sender mail.Sender, siteURL string) *Worker {
	return &Worker{store: st, mail: sender, siteURL: siteURL}
}

// Run крутится до отмены контекста. Вызывать в отдельной горутине.
func (w *Worker) Run(ctx context.Context) {
	log.Print("фоновый воркер запущен")

	tasks := time.NewTicker(taskInterval)
	defer tasks.Stop()
	schedule := time.NewTicker(scheduleInterval)
	defer schedule.Stop()

	// Первый заход сразу: после перезапуска в очереди уже может лежать
	// то, что не успел отправить предыдущий процесс.
	w.processTasks(ctx)

	for {
		select {
		case <-ctx.Done():
			log.Print("фоновый воркер остановлен")
			return
		case <-tasks.C:
			w.processTasks(ctx)
		case <-schedule.C:
			w.runScheduled(ctx)
		}
	}
}

// processTasks разбирает пачку задач из очереди.
func (w *Worker) processTasks(ctx context.Context) {
	tasks, err := w.store.ClaimOutboxTasks(ctx, batchSize)
	if err != nil {
		// База недоступна — не страшно и не повод падать: попробуем
		// через taskInterval. Задачи никуда не делись, они в базе.
		if ctx.Err() == nil {
			log.Print("воркер: не удалось взять задачи: ", err)
		}
		return
	}

	for _, t := range tasks {
		err := w.handle(ctx, t)
		// Итог записываем контекстом, который не отменяется вместе
		// с сигналом остановки: иначе при выключении сервера мы бы
		// отправили письмо и не смогли отметить, что оно ушло.
		mark := context.WithoutCancel(ctx)
		if err != nil {
			log.Printf("воркер: задача %d (%s), попытка %d: %v", t.ID, t.Topic, t.Attempts, err)
			if err := w.store.MarkOutboxFailed(mark, t.ID, t.Attempts, err); err != nil {
				log.Print("воркер: не удалось отметить неудачу: ", err)
			}
			continue
		}
		if err := w.store.MarkOutboxSent(mark, t.ID); err != nil {
			// Письмо ушло, а отметки нет — задача вернётся по истечении
			// аренды и письмо придёт второй раз. Это осознанный выбор
			// в пользу «лучше дубль, чем потеря»; см. миграцию 00006.
			log.Print("воркер: не удалось отметить отправку: ", err)
		}
	}
}

// handle выполняет одну задачу. Возвращённая ошибка означает «повторить
// позже» — все они временные по своей природе (почта не ответила, база
// моргнула). Постоянные ошибки отсекает outboxMaxAttempts.
func (w *Worker) handle(ctx context.Context, t store.OutboxTask) error {
	switch t.Topic {
	case store.TopicOrderCreated:
		var p store.OrderCreatedPayload
		if err := json.Unmarshal(t.Payload, &p); err != nil {
			return err
		}
		o, err := w.store.StaffOrderByID(ctx, p.OrderID)
		if err != nil {
			return err
		}
		return w.mail.Send(ctx, orderCreatedLetter(o, w.siteURL))

	case store.TopicTicketReplied:
		var p store.TicketRepliedPayload
		if err := json.Unmarshal(t.Payload, &p); err != nil {
			return err
		}
		n, err := w.store.TicketNoticeByID(ctx, p.TicketID)
		if err != nil {
			return err
		}
		return w.mail.Send(ctx, ticketRepliedLetter(n, w.siteURL))

	case store.TopicStaffInvited:
		var p store.StaffInvitedPayload
		if err := json.Unmarshal(t.Payload, &p); err != nil {
			return err
		}
		return w.mail.Send(ctx, staffInvitedLetter(p, w.siteURL))
	}
	// Неизвестный топик — скорее всего откатили код, а задачи от новой
	// версии остались. Повторять бессмысленно, но и молча съедать нельзя.
	return fmt.Errorf("неизвестный тип задачи %q", t.Topic)
}

// runScheduled — дела по времени, а не по событию. Их объединяет одно:
// сделать это некому. Никакой запрос пользователя не наступает в момент,
// когда заказ пора отменить, а обращение — закрыть.
func (w *Worker) runScheduled(ctx context.Context) {
	if n, err := w.store.CancelStaleUnpaidOrders(ctx, unpaidTTL); err != nil {
		w.logScheduleError(ctx, "отмена неоплаченных заказов", err)
	} else if n > 0 {
		log.Printf("воркер: отменено неоплаченных заказов: %d (товар вернулся на склад)", n)
	}

	if n, err := w.store.AutoCloseResolvedTickets(ctx, resolvedSilence); err != nil {
		w.logScheduleError(ctx, "автозакрытие обращений", err)
	} else if n > 0 {
		log.Printf("воркер: закрыто решённых обращений: %d", n)
	}

	if n, err := w.store.DeleteOldOutbox(ctx, outboxKeep); err != nil {
		w.logScheduleError(ctx, "уборка очереди", err)
	} else if n > 0 {
		log.Printf("воркер: удалено старых задач: %d", n)
	}

	// Задачи, на которых воркер сдался, — единственное, что здесь
	// требует человека. Пока в панели их не видно, напоминаем в логе.
	if n, err := w.store.OutboxGaveUp(ctx); err == nil && n > 0 {
		log.Printf("воркер: ВНИМАНИЕ, задач в мёртвых: %d — посмотрите outbox с failed_at", n)
	}
}

// logScheduleError молчит, если ошибка вызвана остановкой сервера:
// «context canceled» в логе выглядит как поломка, а это штатный выход.
func (w *Worker) logScheduleError(ctx context.Context, what string, err error) {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return
	}
	log.Printf("воркер: %s: %v", what, err)
}
