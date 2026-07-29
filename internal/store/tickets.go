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

// TicketWithMessages — тикет целиком: шапка и вся переписка.
func (s *Store) TicketWithMessages(ctx context.Context, ticketID int64) (Ticket, []TicketMessage, error) {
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
		SELECT m.id, u.name, u.role = 'support', m.body, m.created_at
		FROM ticket_messages m
		JOIN users u ON u.id = m.author_id
		WHERE m.ticket_id = $1
		ORDER BY m.created_at, m.id`, ticketID)
	if err != nil {
		return Ticket{}, nil, err
	}
	defer rows.Close()

	messages := []TicketMessage{}
	for rows.Next() {
		var m TicketMessage
		if err := rows.Scan(&m.ID, &m.Author, &m.FromSupport, &m.Body, &m.CreatedAt); err != nil {
			return Ticket{}, nil, err
		}
		messages = append(messages, m)
	}
	return t, messages, rows.Err()
}

// AddTicketMessage добавляет ответ и поднимает updated_at тикета,
// чтобы он всплыл наверх в списках у клиента и поддержки.
func (s *Store) AddTicketMessage(ctx context.Context, ticketID, authorID int64, body string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO ticket_messages (ticket_id, author_id, body)
		VALUES ($1, $2, $3)`, ticketID, authorID, body)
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

// OrderBelongsTo проверяет, что заказ принадлежит пользователю:
// чужой номер заказа к тикету не привяжешь.
func (s *Store) OrderBelongsTo(ctx context.Context, orderID, customerID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM orders WHERE id = $1 AND customer_id = $2)`,
		orderID, customerID).Scan(&ok)
	return ok, err
}
