package store

import "context"

// NewOrder — данные для создания заказа. Цены здесь уже пересчитаны
// сервером по каталогу: клиентским ценам верить нельзя.
type NewOrder struct {
	CustomerID       *int64 // nil = гостевой заказ
	RecipientName    string
	Email            string
	Phone            string
	DeliveryMethod   string
	City             string
	Address          string
	Postcode         string
	Comment          string
	SubtotalKopecks  int
	DeliveryKopecks  int
	Items            []NewOrderItem
}

type NewOrderItem struct {
	ProductID        int64
	Name             string
	UnitPriceKopecks int
	Qty              int
}

// CreateOrder пишет заказ, его позиции и платёж «при получении»
// одной транзакцией: либо всё, либо ничего.
func (s *Store) CreateOrder(ctx context.Context, o NewOrder) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // после Commit это безопасный no-op

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO orders (customer_id, recipient_name, email, phone,
		                    delivery_method, delivery_city, delivery_address,
		                    delivery_postcode, subtotal_kopecks, delivery_kopecks,
		                    total_kopecks, offer_accepted_at, comment)
		VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8, ''),
		        $9, $10, $9::int + $10::int, now(), nullif($11, ''))
		RETURNING id`,
		o.CustomerID, o.RecipientName, o.Email, o.Phone,
		o.DeliveryMethod, o.City, o.Address, o.Postcode,
		o.SubtotalKopecks, o.DeliveryKopecks, o.Comment).Scan(&id)
	if err != nil {
		return 0, err
	}

	for _, it := range o.Items {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO order_items (order_id, product_id, product_name,
			                         unit_price_kopecks, qty)
			VALUES ($1, $2, $3, $4, $5)`,
			id, it.ProductID, it.Name, it.UnitPriceKopecks, it.Qty)
		if err != nil {
			return 0, err
		}
	}

	// До подключения ЮKassa единственный способ — оплата при получении.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO payments (order_id, method, amount_kopecks)
		VALUES ($1, 'on_delivery', $2)`,
		id, o.SubtotalKopecks+o.DeliveryKopecks)
	if err != nil {
		return 0, err
	}

	return id, tx.Commit()
}
