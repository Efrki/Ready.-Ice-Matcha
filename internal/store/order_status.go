package store

import "fmt"

// Статусы заказа. Список повторяет CHECK в миграции 00004 —
// база не даст записать ничего другого, даже если ошибётся код.
const (
	StatusNew             = "new"              // создан, оплата при получении
	StatusAwaitingPayment = "awaiting_payment" // ждём оплату онлайн
	StatusPaid            = "paid"
	StatusPacking         = "packing" // склад собирает заказ
	StatusShipped         = "shipped"
	StatusDelivered       = "delivered"
	StatusCancelled       = "cancelled"
	StatusRefunded        = "refunded"
)

// allowedTransitions — из какого статуса в какой можно перейти.
//
// Смысл таблицы: статус нельзя «просто присвоить». Иначе рано или поздно
// появится доставленный заказ, который снова стал новым, или отменённый —
// отгруженным. Здесь это невозможно by design.
//
// cancelled и refunded — конечные: из них выходов нет.
var allowedTransitions = map[string][]string{
	StatusNew:             {StatusAwaitingPayment, StatusPaid, StatusPacking, StatusCancelled},
	StatusAwaitingPayment: {StatusPaid, StatusCancelled},
	StatusPaid:            {StatusPacking, StatusCancelled, StatusRefunded},
	StatusPacking:         {StatusShipped, StatusCancelled},
	StatusShipped:         {StatusDelivered, StatusRefunded},
	StatusDelivered:       {StatusRefunded},
	StatusCancelled:       {},
	StatusRefunded:        {},
}

// stockReturningStatuses — переходы в эти статусы возвращают товар на склад.
// Заказ не состоялся, значит зарезервированные под него банки снова свободны.
var stockReturningStatuses = map[string]bool{
	StatusCancelled: true,
	StatusRefunded:  true,
}

// CanTransition сообщает, разрешён ли переход. Отдельная функция без БД —
// её легко покрыть тестами, чем мы и пользуемся в order_status_test.go.
func CanTransition(from, to string) bool {
	for _, s := range allowedTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// ErrBadTransition — попытка недопустимого перехода. Это не сбой сервера,
// а неверное действие: наверх уходит как 409, а не как 500.
type ErrBadTransition struct{ From, To string }

func (e ErrBadTransition) Error() string {
	return fmt.Sprintf("недопустимый переход заказа: %s → %s", e.From, e.To)
}
