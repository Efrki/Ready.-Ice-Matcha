package worker

import (
	"fmt"
	"strings"

	"readyice/internal/mail"
	"readyice/internal/store"
)

// Тексты писем. Держим их в коде, а не в шаблонах на диске: писем мало,
// они короткие, а любая правка всё равно требует пересборки — панель
// у нас лежит внутри бинарника по той же причине.
//
// Все письма — простой текст и на «вы». Ссылки полные, с доменом:
// в почте относительный адрес никуда не ведёт.

// roleRU — как называется роль в письме. Человеку нужно понимать,
// куда его зовут, а не читать слово warehouse.
var roleRU = map[string]string{
	store.RoleSupport:   "поддержка",
	store.RoleWarehouse: "склад",
	store.RoleAdmin:     "администратор",
}

// rubles переводит копейки в текст цены. Копейки внутри — потому что
// в деньгах float — это ошибка, которая копится незаметно.
func rubles(kopecks int) string {
	return fmt.Sprintf("%d,%02d ₽", kopecks/100, kopecks%100)
}

func orderCreatedLetter(o store.StaffOrder, siteURL string) mail.Message {
	var items strings.Builder
	for _, it := range o.Items {
		fmt.Fprintf(&items, "— %s × %d\n", it.Name, it.Qty)
	}
	body := fmt.Sprintf(`Здравствуйте, %s!

Мы получили ваш заказ №%d.

%sИтого: %s

Доставка: %s, %s
Оплата: при получении.

Мы соберём заказ и свяжемся с вами по телефону %s.
Следить за заказом можно в личном кабинете: %s/account.html

С уважением,
Ready. Matcha Ice`,
		o.RecipientName, o.ID, items.String(), rubles(o.TotalKopecks),
		o.City, o.Address, o.Phone, siteURL)

	return mail.Message{
		To:      o.Email,
		Subject: fmt.Sprintf("Заказ №%d принят", o.ID),
		Body:    body,
	}
}

func ticketRepliedLetter(n store.TicketNotice, siteURL string) mail.Message {
	body := fmt.Sprintf(`Здравствуйте, %s!

По вашему обращению №%d «%s» есть ответ:

%s

Ответить можно в личном кабинете: %s/account.html

С уважением,
Ready. Matcha Ice`,
		n.CustomerName, n.ID, n.Subject, quote(n.LastMessage), siteURL)

	return mail.Message{
		To:      n.CustomerEmail,
		Subject: fmt.Sprintf("Ответ по обращению №%d", n.ID),
		Body:    body,
	}
}

func staffInvitedLetter(p store.StaffInvitedPayload, siteURL string) mail.Message {
	role := roleRU[p.Role]
	if role == "" {
		role = p.Role
	}
	// Токен уходит во фрагменте ссылки (после #). Браузер фрагмент
	// на сервер не отправляет вообще, поэтому токен не попадёт
	// ни в наш лог запросов, ни в заголовок Referer чужого сайта.
	body := fmt.Sprintf(`Здравствуйте!

Вас приглашают работать в панели Ready. Matcha Ice.
Роль: %s.

Ссылка одноразовая и действует трое суток:
%s/invite.html#%s

Если вы не ждали этого письма — просто удалите его,
без перехода по ссылке ничего не произойдёт.

С уважением,
Ready. Matcha Ice`, role, siteURL, p.Token)

	return mail.Message{
		To:      p.Email,
		Subject: "Приглашение в панель Ready. Matcha Ice",
		Body:    body,
	}
}

// quote сдвигает цитируемый текст вправо, чтобы в письме было видно,
// где чужие слова, а где наши.
func quote(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i, l := range lines {
		lines[i] = "    " + strings.TrimRight(l, " \t\r")
	}
	return strings.Join(lines, "\n")
}
