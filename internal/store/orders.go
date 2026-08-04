package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// NewOrder — данные для создания заказа. Цены здесь уже пересчитаны
// сервером по каталогу: клиентским ценам верить нельзя.
type NewOrder struct {
	CustomerID      *int64 // nil = гостевой заказ
	RecipientName   string
	Email           string
	Phone           string
	DeliveryMethod  string
	City            string
	Address         string
	Postcode        string
	Comment         string
	SubtotalKopecks int
	DeliveryKopecks int
	Items           []NewOrderItem
	// IdempotencyKey — случайная строка от браузера. Повторный запрос
	// с тем же ключом не создаёт второй заказ, а возвращает первый.
	IdempotencyKey string
}

type NewOrderItem struct {
	ProductID        int64
	Name             string
	UnitPriceKopecks int
	Qty              int
}

// CreatedOrder — результат оформления. Duplicate = true означает, что
// заказ с таким ключом уже был: мы вернули старый, а не создали новый.
type CreatedOrder struct {
	ID              int64
	SubtotalKopecks int
	DeliveryKopecks int
	TotalKopecks    int
	Duplicate       bool
}

// CreateOrder пишет заказ, его позиции, платёж «при получении», списывает
// товар со склада и заводит первое событие в истории — одной транзакцией.
// Либо всё вместе, либо ничего: заказа без списания остатка не бывает.
func (s *Store) CreateOrder(ctx context.Context, o NewOrder) (CreatedOrder, error) {
	// Быстрый путь: такой ключ уже приходил — заказ создан, повторять нечего.
	if o.IdempotencyKey != "" {
		if existing, err := s.orderByIdempotencyKey(ctx, o.IdempotencyKey); err == nil {
			return existing, nil
		} else if !errors.Is(err, ErrNotFound) {
			return CreatedOrder{}, err
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CreatedOrder{}, err
	}
	defer tx.Rollback() //nolint:errcheck // после Commit это безопасный no-op

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO orders (customer_id, recipient_name, email, phone,
		                    delivery_method, delivery_city, delivery_address,
		                    delivery_postcode, subtotal_kopecks, delivery_kopecks,
		                    total_kopecks, offer_accepted_at, comment,
		                    idempotency_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8, ''),
		        $9, $10, $9::int + $10::int, now(), nullif($11, ''),
		        nullif($12, ''))
		RETURNING id`,
		o.CustomerID, o.RecipientName, o.Email, o.Phone,
		o.DeliveryMethod, o.City, o.Address, o.Postcode,
		o.SubtotalKopecks, o.DeliveryKopecks, o.Comment,
		o.IdempotencyKey).Scan(&id)
	if err != nil {
		// Гонка: два одинаковых запроса пришли одновременно, проверка выше
		// оба пропустила, но UNIQUE-индекс пропустил только один.
		// Проигравший забирает уже созданный заказ.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && o.IdempotencyKey != "" {
			return s.orderByIdempotencyKey(ctx, o.IdempotencyKey)
		}
		return CreatedOrder{}, err
	}

	for _, it := range o.Items {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO order_items (order_id, product_id, product_name,
			                         unit_price_kopecks, qty)
			VALUES ($1, $2, $3, $4, $5)`,
			id, it.ProductID, it.Name, it.UnitPriceKopecks, it.Qty)
		if err != nil {
			return CreatedOrder{}, err
		}
	}

	// Резерв склада внутри той же транзакции. Не хватило товара —
	// откатывается весь заказ целиком.
	if err := reserveStock(ctx, tx, id, o.Items); err != nil {
		return CreatedOrder{}, err
	}

	// До подключения ЮKassa единственный способ — оплата при получении.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO payments (order_id, method, amount_kopecks)
		VALUES ($1, 'on_delivery', $2)`,
		id, o.SubtotalKopecks+o.DeliveryKopecks)
	if err != nil {
		return CreatedOrder{}, err
	}

	// Первое событие истории: from_status пустой, заказа до этого не было.
	if err := insertOrderEvent(ctx, tx, id, "", StatusNew,
		Actor{Kind: ActorCustomer, ID: o.CustomerID}, ""); err != nil {
		return CreatedOrder{}, err
	}

	// Письмо-подтверждение ставим в очередь здесь же, в транзакции заказа.
	// Не отправляем прямо сейчас: SMTP отвечает секунды, а покупатель
	// в это время смотрит на крутилку. Подробности — в миграции 00006.
	if err := enqueueOutbox(ctx, tx, TopicOrderCreated,
		OrderCreatedPayload{OrderID: id}); err != nil {
		return CreatedOrder{}, err
	}

	if err := tx.Commit(); err != nil {
		return CreatedOrder{}, err
	}
	return CreatedOrder{
		ID:              id,
		SubtotalKopecks: o.SubtotalKopecks,
		DeliveryKopecks: o.DeliveryKopecks,
		TotalKopecks:    o.SubtotalKopecks + o.DeliveryKopecks,
	}, nil
}

func (s *Store) orderByIdempotencyKey(ctx context.Context, key string) (CreatedOrder, error) {
	var o CreatedOrder
	err := s.db.QueryRowContext(ctx, `
		SELECT id, subtotal_kopecks, delivery_kopecks, total_kopecks
		FROM orders WHERE idempotency_key = $1`, key).
		Scan(&o.ID, &o.SubtotalKopecks, &o.DeliveryKopecks, &o.TotalKopecks)
	if errors.Is(err, sql.ErrNoRows) {
		return CreatedOrder{}, ErrNotFound
	}
	if err != nil {
		return CreatedOrder{}, err
	}
	o.Duplicate = true
	return o, nil
}

// ------------------------------------------------------------
// Смена статуса
// ------------------------------------------------------------

// Кто инициировал переход — нужно для истории заказа.
const (
	ActorCustomer = "customer"
	ActorStaff    = "staff"
	ActorSystem   = "system" // вебхук оплаты, фоновый воркер
)

type Actor struct {
	Kind string
	ID   *int64
}

// SetOrderStatus переводит заказ в новый статус, если такой переход
// разрешён, и пишет об этом в историю. Отмена и возврат возвращают
// товар на склад.
func (s *Store) SetOrderStatus(ctx context.Context, orderID int64, to string, actor Actor, note string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	// FOR UPDATE: пока мы решаем, разрешён ли переход, никто другой
	// этот же заказ не тронет — иначе два сотрудника одновременно
	// переведут его в разные статусы.
	var from string
	err = tx.QueryRowContext(ctx,
		`SELECT status FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	if !CanTransition(from, to) {
		return ErrBadTransition{From: from, To: to}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE orders SET status = $2 WHERE id = $1`, orderID, to); err != nil {
		return err
	}

	if stockReturningStatuses[to] {
		if err := returnStock(ctx, tx, orderID); err != nil {
			return err
		}
	}

	if err := insertOrderEvent(ctx, tx, orderID, from, to, actor, note); err != nil {
		return err
	}
	return tx.Commit()
}

// CancelStaleUnpaidOrders отменяет заказы, зависшие в ожидании оплаты,
// и возвращает число отменённых.
//
// Зачем: товар списывается со склада в момент оформления. Если человек
// нажал «оплатить» и закрыл вкладку, банки остаются зарезервированными
// под заказ, которого не будет, — и склад врёт в меньшую сторону.
//
// Отменяем не UPDATE-ом, а через SetOrderStatus: там и проверка перехода,
// и возврат товара на склад, и запись в историю с actor = system.
// Дублировать это здесь — верный способ однажды разойтись.
//
// Пока онлайн-оплаты нет, заказы создаются сразу в new («при получении»)
// и эта задача не находит ничего. Так и задумано: она включится в тот
// день, когда появится ЮKassa, и не потребует о себе вспоминать.
func (s *Store) CancelStaleUnpaidOrders(ctx context.Context, olderThan time.Duration) (int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM orders
		WHERE status = $1 AND created_at < now() - $2::interval
		ORDER BY id`, StatusAwaitingPayment, olderThan.String())
	if err != nil {
		return 0, err
	}
	// Сначала собираем номера и закрываем rows: держать курсор открытым,
	// пока в цикле идут другие запросы, — способ занять весь пул соединений.
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	done := 0
	for _, id := range ids {
		err := s.SetOrderStatus(ctx, id, StatusCancelled,
			Actor{Kind: ActorSystem}, "не оплачен вовремя")
		// Заказ мог уйти из ожидания оплаты, пока мы читали список, —
		// это не ошибка, просто пропускаем его.
		if errors.Is(err, ErrNotFound) {
			continue
		}
		var bad ErrBadTransition
		if errors.As(err, &bad) {
			continue
		}
		if err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

func insertOrderEvent(ctx context.Context, tx *sql.Tx, orderID int64, from, to string, actor Actor, note string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO order_events (order_id, from_status, to_status,
		                          actor_kind, actor_id, note)
		VALUES ($1, nullif($2, ''), $3, $4, $5, nullif($6, ''))`,
		orderID, from, to, actor.Kind, actor.ID, note)
	return err
}

// ------------------------------------------------------------
// Заказы глазами сотрудника
// ------------------------------------------------------------

// StaffOrder — то, что нужно складу, чтобы собрать и отправить заказ:
// состав, контакты, адрес. Клиенту такой объём не отдаётся.
type StaffOrder struct {
	ID             int64              `json:"id"`
	CreatedAt      time.Time          `json:"created_at"`
	Status         string             `json:"status"`
	RecipientName  string             `json:"recipient_name"`
	Email          string             `json:"email"`
	Phone          string             `json:"phone"`
	DeliveryMethod string             `json:"delivery_method"`
	City           string             `json:"city"`
	Address        string             `json:"address"`
	Postcode       string             `json:"postcode"`
	Comment        string             `json:"comment"`
	TotalKopecks   int                `json:"total_kopecks"`
	NextStatuses   []string           `json:"next_statuses"` // куда отсюда можно перевести
	Items          []OrderItemSummary `json:"items"`
}

// StaffOrders — лента заказов. Пустой status означает «в работе»:
// доставленные, отменённые и возвращённые складу каждый день не нужны.
//
// query — поиск по номеру, почте, телефону или имени получателя. Пока
// он задан, фильтр по статусу не применяется: человек, который называет
// номер заказа, ищет именно его, а не «его среди новых».
func (s *Store) StaffOrders(ctx context.Context, status, query string) ([]StaffOrder, error) {
	return s.staffOrders(ctx, status, query, nil)
}

// StaffOrderByID — один заказ целиком. Нужен карточке обращения:
// тикет ссылается на заказ, и поддержка должна видеть, что там внутри.
func (s *Store) StaffOrderByID(ctx context.Context, id int64) (StaffOrder, error) {
	orders, err := s.staffOrders(ctx, "", "", &id)
	if err != nil {
		return StaffOrder{}, err
	}
	if len(orders) == 0 {
		return StaffOrder{}, ErrNotFound
	}
	return orders[0], nil
}

func (s *Store) staffOrders(ctx context.Context, status, query string, id *int64) ([]StaffOrder, error) {
	// Один CASE вместо трёх похожих запросов: сверху вниз — точный
	// номер, поиск, фильтр по статусу, лента по умолчанию.
	// Телефон и почту ищем подстрокой: клиент диктует «...4455»,
	// а в базе лежит полный номер в неизвестно каком формате.
	const q = `
		SELECT id, created_at, status, recipient_name, email, phone,
		       delivery_method, delivery_city, delivery_address,
		       coalesce(delivery_postcode, ''), coalesce(comment, ''), total_kopecks
		FROM orders
		WHERE CASE
		        WHEN $3::bigint IS NOT NULL THEN id = $3
		        WHEN $2 <> '' THEN id::text = $2
		                          OR email ILIKE '%' || $2 || '%'
		                          OR phone ILIKE '%' || $2 || '%'
		                          OR recipient_name ILIKE '%' || $2 || '%'
		        WHEN $1 <> '' THEN status = $1
		        ELSE status NOT IN ('delivered', 'cancelled', 'refunded')
		      END
		ORDER BY id DESC
		LIMIT 200`
	rows, err := s.db.QueryContext(ctx, q, status, query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := []StaffOrder{}
	index := map[int64]int{}
	for rows.Next() {
		var o StaffOrder
		err := rows.Scan(&o.ID, &o.CreatedAt, &o.Status, &o.RecipientName, &o.Email,
			&o.Phone, &o.DeliveryMethod, &o.City, &o.Address, &o.Postcode,
			&o.Comment, &o.TotalKopecks)
		if err != nil {
			return nil, err
		}
		o.Items = []OrderItemSummary{}
		// Кнопки в панели рисуются по этому списку — фронтенд не хранит
		// свою копию правил переходов и не может с ней разойтись.
		o.NextStatuses = allowedTransitions[o.Status]
		index[o.ID] = len(orders)
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return orders, nil
	}

	// Позиции всех показанных заказов одним запросом (снова не N+1).
	ids := make([]int64, 0, len(orders))
	for _, o := range orders {
		ids = append(ids, o.ID)
	}
	itemRows, err := s.db.QueryContext(ctx, `
		SELECT order_id, product_name, qty
		FROM order_items WHERE order_id = ANY($1)
		ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	defer itemRows.Close()

	for itemRows.Next() {
		var (
			orderID int64
			it      OrderItemSummary
		)
		if err := itemRows.Scan(&orderID, &it.Name, &it.Qty); err != nil {
			return nil, err
		}
		orders[index[orderID]].Items = append(orders[index[orderID]].Items, it)
	}
	return orders, itemRows.Err()
}

// ------------------------------------------------------------
// История заказов для личного кабинета
// ------------------------------------------------------------

type OrderSummary struct {
	ID           int64              `json:"id"`
	CreatedAt    time.Time          `json:"created_at"`
	Status       string             `json:"status"`
	TotalKopecks int                `json:"total_kopecks"`
	Items        []OrderItemSummary `json:"items"`
}

type OrderItemSummary struct {
	Name string `json:"name"`
	Qty  int    `json:"qty"`
}

// OrdersByCustomer возвращает заказы пользователя, свежие сверху.
// Два запроса вместо N+1: сначала заказы, потом все их позиции разом.
func (s *Store) OrdersByCustomer(ctx context.Context, customerID int64) ([]OrderSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, created_at, status, total_kopecks
		FROM orders WHERE customer_id = $1
		ORDER BY id DESC`, customerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := []OrderSummary{}
	index := map[int64]int{} // id заказа → позиция в срезе
	for rows.Next() {
		var o OrderSummary
		if err := rows.Scan(&o.ID, &o.CreatedAt, &o.Status, &o.TotalKopecks); err != nil {
			return nil, err
		}
		o.Items = []OrderItemSummary{}
		index[o.ID] = len(orders)
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	itemRows, err := s.db.QueryContext(ctx, `
		SELECT oi.order_id, oi.product_name, oi.qty
		FROM order_items oi
		JOIN orders o ON o.id = oi.order_id
		WHERE o.customer_id = $1
		ORDER BY oi.id`, customerID)
	if err != nil {
		return nil, err
	}
	defer itemRows.Close()

	for itemRows.Next() {
		var (
			orderID int64
			it      OrderItemSummary
		)
		if err := itemRows.Scan(&orderID, &it.Name, &it.Qty); err != nil {
			return nil, err
		}
		i := index[orderID]
		orders[i].Items = append(orders[i].Items, it)
	}
	return orders, itemRows.Err()
}
