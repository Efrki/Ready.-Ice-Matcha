package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// Причины движения по складу — повторяют CHECK из миграции 00004.
const (
	ReasonReceipt  = "receipt"  // приняли партию
	ReasonOrder    = "order"    // ушло в заказ
	ReasonReturn   = "return"   // вернулось из отменённого заказа
	ReasonWriteoff = "writeoff" // списали: брак, срок годности
	ReasonRecount  = "recount"  // инвентаризация
)

// Источник данных о движении.
const (
	SourceManual = "manual" // человек: склад ввёл руками
	SourceOrder  = "order"  // сайт: продажа
	SourceImport = "import" // выгрузка из внешней системы (1С и т.п.)
)

var (
	// ErrOutOfStock — товара на складе меньше, чем просят.
	ErrOutOfStock = errors.New("товара нет в наличии")
	// ErrDuplicateMovement — движение с таким external_id уже проведено.
	// Не ошибка, а защита: тот же документ загрузили второй раз.
	ErrDuplicateMovement = errors.New("этот документ уже проведён")
)

// ------------------------------------------------------------
// Приёмка и корректировки — то, чем пользуется склад
// ------------------------------------------------------------

// StockChange — одно движение по складу, введённое человеком или импортом.
type StockChange struct {
	Slug       string // товар
	Delta      int    // +принять, −списать
	Reason     string // ReasonReceipt / ReasonWriteoff / ...
	Source     string // SourceManual / SourceImport
	ExternalID string // номер накладной или документа из 1С, если есть
	Note       string
	ActorID    *int64 // кто провёл; nil — система
}

// AdjustStock проводит движение по складу и меняет остаток — одной
// транзакцией, иначе журнал и остаток разъедутся.
//
// Возвращает остаток после операции.
func (s *Store) AdjustStock(ctx context.Context, c StockChange) (int, error) {
	if c.Delta == 0 {
		return 0, errors.New("количество не может быть нулевым")
	}
	if c.Source == "" {
		c.Source = SourceManual
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // после Commit это безопасный no-op

	var productID int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM products WHERE slug = $1`, c.Slug).Scan(&productID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}

	// CHECK (stock >= 0) в базе не даст увести остаток в минус —
	// но сообщение об ошибке хочется человеческое, поэтому проверяем сами.
	var stock int
	err = tx.QueryRowContext(ctx, `
		UPDATE products SET stock = stock + $2
		WHERE id = $1 AND stock + $2 >= 0
		RETURNING stock`, productID, c.Delta).Scan(&stock)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%w: списать больше, чем лежит на складе, нельзя", ErrOutOfStock)
	}
	if err != nil {
		return 0, err
	}

	if err := insertMovement(ctx, tx, movement{
		productID:  productID,
		delta:      c.Delta,
		reason:     c.Reason,
		source:     c.Source,
		externalID: c.ExternalID,
		note:       c.Note,
		actorID:    c.ActorID,
	}); err != nil {
		return 0, err
	}

	return stock, tx.Commit()
}

// RecountStock — инвентаризация: склад пересчитал товар и назвал фактическое
// количество. Разницу вычисляем сами и проводим её как движение, чтобы
// в журнале осталось «было 40, стало 37».
func (s *Store) RecountStock(ctx context.Context, slug string, actual int, note string, actorID *int64) (int, error) {
	if actual < 0 {
		return 0, errors.New("количество не может быть отрицательным")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck

	// FOR UPDATE держит строку до конца транзакции: если в этот момент
	// оформляется заказ, он подождёт и не собьёт пересчёт.
	var (
		productID int64
		current   int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT id, stock FROM products WHERE slug = $1 FOR UPDATE`, slug).
		Scan(&productID, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}

	delta := actual - current
	if delta == 0 {
		return current, tx.Commit() // сошлось, писать нечего
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE products SET stock = $2 WHERE id = $1`, productID, actual); err != nil {
		return 0, err
	}
	if err := insertMovement(ctx, tx, movement{
		productID: productID,
		delta:     delta,
		reason:    ReasonRecount,
		source:    SourceManual,
		note:      note,
		actorID:   actorID,
	}); err != nil {
		return 0, err
	}

	return actual, tx.Commit()
}

// ------------------------------------------------------------
// Чтение остатков
// ------------------------------------------------------------

type StockLevel struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Stock      int    `json:"stock"`
	TrackStock bool   `json:"track_stock"`
	IsActive   bool   `json:"is_active"`
}

// StockLevels — текущие остатки по всем товарам, включая снятые с витрины.
func (s *Store) StockLevels(ctx context.Context) ([]StockLevel, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT slug, name, stock, track_stock, is_active
		FROM products ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	levels := []StockLevel{}
	for rows.Next() {
		var l StockLevel
		if err := rows.Scan(&l.Slug, &l.Name, &l.Stock, &l.TrackStock, &l.IsActive); err != nil {
			return nil, err
		}
		levels = append(levels, l)
	}
	return levels, rows.Err()
}

// ------------------------------------------------------------
// Внутреннее: списание и возврат внутри транзакции заказа
// ------------------------------------------------------------

type movement struct {
	productID  int64
	delta      int
	reason     string
	source     string
	orderID    *int64
	externalID string
	note       string
	actorID    *int64
}

func insertMovement(ctx context.Context, tx *sql.Tx, m movement) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO stock_movements (product_id, delta, reason, order_id,
		                             actor_id, source, external_id, note)
		VALUES ($1, $2, $3, $4, $5, $6, nullif($7, ''), nullif($8, ''))`,
		m.productID, m.delta, m.reason, m.orderID, m.actorID,
		m.source, m.externalID, m.note)

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		return ErrDuplicateMovement
	}
	return err
}

// reserveStock списывает товар под заказ.
//
// Ключевой момент всей затеи — условие в UPDATE:
//
//	WHERE id = $1 AND (NOT track_stock OR stock >= $2)
//
// Проверка наличия и списание происходят одним запросом, а не «сначала
// прочитали, потом записали». Иначе два покупателя, нажавшие «Оформить»
// одновременно, оба увидят «осталась 1 штука» и оба её купят. Здесь
// второй просто не найдёт строку под условие и получит ErrOutOfStock.
func reserveStock(ctx context.Context, tx *sql.Tx, orderID int64, items []NewOrderItem) error {
	for _, it := range items {
		var tracked bool
		err := tx.QueryRowContext(ctx, `
			UPDATE products
			SET stock = CASE WHEN track_stock THEN stock - $2 ELSE stock END
			WHERE id = $1 AND (NOT track_stock OR stock >= $2)
			RETURNING track_stock`, it.ProductID, it.Qty).Scan(&tracked)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrOutOfStock, it.Name)
		}
		if err != nil {
			return err
		}
		if !tracked {
			continue // товар делается под заказ, склада у него нет
		}
		if err := insertMovement(ctx, tx, movement{
			productID: it.ProductID,
			delta:     -it.Qty,
			reason:    ReasonOrder,
			source:    SourceOrder,
			orderID:   &orderID,
		}); err != nil {
			return err
		}
	}
	return nil
}

// returnStock возвращает на склад всё, что списывалось под заказ.
// Считаем по журналу, а не по позициям заказа: так вернём ровно столько,
// сколько реально списали (у товара могло не быть учёта остатков).
func returnStock(ctx context.Context, tx *sql.Tx, orderID int64) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT product_id, -sum(delta)::int
		FROM stock_movements
		WHERE order_id = $1
		GROUP BY product_id
		HAVING sum(delta) < 0`, orderID)
	if err != nil {
		return err
	}
	defer rows.Close()

	type back struct {
		productID int64
		qty       int
	}
	var toReturn []back
	for rows.Next() {
		var b back
		if err := rows.Scan(&b.productID, &b.qty); err != nil {
			return err
		}
		toReturn = append(toReturn, b)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Курсор закрыт — только теперь пишем в ту же транзакцию.
	for _, b := range toReturn {
		if _, err := tx.ExecContext(ctx,
			`UPDATE products SET stock = stock + $2 WHERE id = $1`,
			b.productID, b.qty); err != nil {
			return err
		}
		if err := insertMovement(ctx, tx, movement{
			productID: b.productID,
			delta:     b.qty,
			reason:    ReasonReturn,
			source:    SourceOrder,
			orderID:   &orderID,
		}); err != nil {
			return err
		}
	}
	return nil
}
