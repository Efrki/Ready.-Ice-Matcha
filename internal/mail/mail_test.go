package mail

import (
	"context"
	"strings"
	"testing"
)

// Главная проверка пакета: перевод строки в адресе или теме не должен
// доходить до почтового сервера. Иначе адрес «a@b.ru\r\nBcc: чужой@…»
// превратится в лишний заголовок, и копия письма уйдёт постороннему.
// Адрес приходит из формы заказа, то есть от кого угодно.
func TestHeaderInjection(t *testing.T) {
	bad := []Message{
		{To: "a@b.ru\r\nBcc: victim@example.com", Subject: "Заказ"},
		{To: "a@b.ru\nBcc: victim@example.com", Subject: "Заказ"},
		{To: "a@b.ru", Subject: "Заказ\r\nBcc: victim@example.com"},
		{To: "не адрес вовсе", Subject: "Заказ"},
	}
	for _, m := range bad {
		if err := checkHeaders(m); err == nil {
			t.Errorf("пропустили опасное письмо: %+v", m)
		}
		// Через LogSender тоже не должно проходить: в разработке
		// такое письмо обязано падать так же, как в бою.
		if err := (LogSender{}).Send(context.Background(), m); err == nil {
			t.Errorf("LogSender пропустил опасное письмо: %+v", m)
		}
	}
	ok := Message{To: "petr@example.com", Subject: "Заказ №1003 принят", Body: "текст"}
	if err := checkHeaders(ok); err != nil {
		t.Errorf("нормальное письмо не прошло проверку: %v", err)
	}
}

// Кириллица в теме обязана быть закодирована, тело — помечено utf-8,
// а строки разделены \r\n. Иначе получатель увидит кракозябры или
// письмо не примет сам сервер.
func TestBuildHeaders(t *testing.T) {
	s := SMTPSender{From: "shop@readyice.ru", Name: "Ready. Matcha Ice"}
	raw := s.build(Message{
		To:      "petr@example.com",
		Subject: "Заказ №1003 принят",
		Body:    "Здравствуйте!\nВаш заказ принят.",
	})

	if strings.Contains(raw, "Subject: Заказ") {
		t.Error("тема ушла в письмо не закодированной")
	}
	for _, want := range []string{
		"=?utf-8?q?", `charset="utf-8"`, "To: petr@example.com", "\r\n\r\n",
	} {
		if !strings.Contains(strings.ToLower(raw), strings.ToLower(want)) {
			t.Errorf("в письме нет %q:\n%s", want, raw)
		}
	}
	// Одиночных \n остаться не должно — только в составе \r\n.
	if strings.Contains(strings.ReplaceAll(raw, "\r\n", ""), "\n") {
		t.Error("в письме остались переводы строки без возврата каретки")
	}
}
