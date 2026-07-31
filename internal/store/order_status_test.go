package store

import "testing"

// Первые тесты в проекте. Начали со статусной машины намеренно: это чистая
// функция без базы, а цена ошибки высокая — неверный переход означает
// отгруженный отменённый заказ или возврат денег дважды.
func TestCanTransition(t *testing.T) {
	cases := []struct {
		name string
		from string
		to   string
		want bool
	}{
		{"обычный путь: создан → оплачен", StatusNew, StatusPaid, true},
		{"оплачен → сборка", StatusPaid, StatusPacking, true},
		{"сборка → отгружен", StatusPacking, StatusShipped, true},
		{"отгружен → доставлен", StatusShipped, StatusDelivered, true},
		{"онлайн-оплата: создан → ждём деньги", StatusNew, StatusAwaitingPayment, true},
		{"деньги пришли", StatusAwaitingPayment, StatusPaid, true},

		{"отмена до оплаты", StatusNew, StatusCancelled, true},
		{"отмена после оплаты", StatusPaid, StatusCancelled, true},
		{"возврат после доставки", StatusDelivered, StatusRefunded, true},

		{"нельзя отгрузить неоплаченный", StatusNew, StatusShipped, false},
		{"нельзя оживить отменённый", StatusCancelled, StatusPaid, false},
		{"нельзя отменить доставленный — только возврат", StatusDelivered, StatusCancelled, false},
		{"нельзя откатить доставку", StatusDelivered, StatusShipped, false},
		{"возврат — конечный статус", StatusRefunded, StatusPaid, false},
		{"нельзя перейти сам в себя", StatusPaid, StatusPaid, false},
		{"несуществующий статус", "чтототам", StatusPaid, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CanTransition(c.from, c.to); got != c.want {
				t.Errorf("CanTransition(%q, %q) = %v, ожидалось %v",
					c.from, c.to, got, c.want)
			}
		})
	}
}

// Все статусы из таблицы переходов должны быть известными строками:
// опечатка в константе иначе тихо создаст «висящий» статус,
// в который можно перейти и из которого нет выхода.
func TestTransitionTargetsAreKnown(t *testing.T) {
	for from, targets := range allowedTransitions {
		for _, to := range targets {
			if _, ok := allowedTransitions[to]; !ok {
				t.Errorf("из %q ведёт переход в неизвестный статус %q", from, to)
			}
		}
	}
}
