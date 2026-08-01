package worker

import (
	"strings"
	"testing"

	"readyice/internal/store"
)

func TestRubles(t *testing.T) {
	cases := []struct {
		kopecks int
		want    string
	}{
		{0, "0,00 ₽"},
		{69000, "690,00 ₽"},
		{69050, "690,50 ₽"},
		{5, "0,05 ₽"},
		{138000, "1380,00 ₽"},
	}
	for _, c := range cases {
		if got := rubles(c.kopecks); got != c.want {
			t.Errorf("rubles(%d) = %q, ожидали %q", c.kopecks, got, c.want)
		}
	}
}

// В письме о заказе клиент должен увидеть номер, состав и сумму —
// ровно то, за чем он в это письмо и полезет.
func TestOrderCreatedLetter(t *testing.T) {
	o := store.StaffOrder{
		ID:            1003,
		RecipientName: "Пётр",
		Email:         "petr@example.com",
		Phone:         "+7 900 000-00-00",
		City:          "Москва",
		Address:       "ул. Пример, 1",
		TotalKopecks:  138000,
		Items: []store.OrderItemSummary{
			{Name: "Матча", Qty: 2},
		},
	}
	m := orderCreatedLetter(o, "https://readyice.ru")

	if m.To != o.Email {
		t.Errorf("письмо ушло не туда: %q", m.To)
	}
	for _, want := range []string{"1003", "Пётр", "Матча × 2", "1380,00 ₽", "Москва"} {
		if !strings.Contains(m.Subject+m.Body, want) {
			t.Errorf("в письме нет %q:\n%s", want, m.Body)
		}
	}
}

// Ссылка приглашения должна быть полной и с токеном во фрагменте:
// относительный адрес в почте никуда не ведёт, а токен в пути попал бы
// в логи сервера.
func TestStaffInvitedLetter(t *testing.T) {
	m := staffInvitedLetter(store.StaffInvitedPayload{
		Email: "new@example.com",
		Role:  store.RoleWarehouse,
		Token: "СЕКРЕТ",
	}, "https://readyice.ru")

	if !strings.Contains(m.Body, "https://readyice.ru/invite.html#СЕКРЕТ") {
		t.Errorf("нет рабочей ссылки приглашения:\n%s", m.Body)
	}
	if !strings.Contains(m.Body, "склад") {
		t.Errorf("роль не названа по-русски:\n%s", m.Body)
	}
}

// Ответ поддержки уходит клиенту вместе с текстом ответа — иначе письмо
// заставляет идти на сайт, чтобы узнать, что там написали.
func TestTicketRepliedLetter(t *testing.T) {
	m := ticketRepliedLetter(store.TicketNotice{
		ID:            7,
		Subject:       "Когда приедет заказ?",
		CustomerName:  "Пётр",
		CustomerEmail: "petr@example.com",
		LastMessage:   "Заказ уехал, трек 123.",
	}, "https://readyice.ru")

	if m.To != "petr@example.com" {
		t.Errorf("письмо ушло не туда: %q", m.To)
	}
	for _, want := range []string{"№7", "Когда приедет заказ?", "трек 123"} {
		if !strings.Contains(m.Subject+m.Body, want) {
			t.Errorf("в письме нет %q:\n%s", want, m.Body)
		}
	}
}
