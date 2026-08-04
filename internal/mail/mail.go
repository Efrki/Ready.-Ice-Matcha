// Пакет mail — отправка писем. Один слой на всё: подтверждения заказов,
// ответы поддержки, приглашения сотрудникам. Кто именно шлёт письмо
// (реальный SMTP или лог в терминале) решается один раз при старте.
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// Message — письмо в самом простом виде. HTML не делаем намеренно:
// простой текст доходит везде, не ломается в почтовых клиентах
// и не выглядит как рассылка, которую фильтр отправит в спам.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Sender — интерфейс отправки. Ради него весь пакет: воркер не знает,
// уходит письмо в интернет или в лог, и его код от этого не меняется.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// ErrBadAddress — в адресе или теме перевод строки.
//
// Это не придирка: заголовки письма разделяются переводом строки,
// поэтому адрес вида "a@b.ru\r\nBcc: кто-угодно@..." превращается
// в лишний заголовок, и письмо уходит третьему лицу. Адрес приходит
// из формы заказа, то есть от постороннего человека, — проверяем.
var ErrBadAddress = errors.New("недопустимый символ в адресе или теме письма")

// LogSender печатает письмо в лог вместо отправки.
//
// Это рабочий режим разработки, а не заглушка «на потом»: почтовые
// доступы появятся вместе с боевым доменом, а очередь, шаблоны и
// повторы нужно проверять уже сейчас.
type LogSender struct{}

func (LogSender) Send(_ context.Context, m Message) error {
	if err := checkHeaders(m); err != nil {
		return err
	}
	log.Printf("письмо (SMTP не настроен) → %s: %s\n%s", m.To, m.Subject, m.Body)
	return nil
}

// SMTPSender отправляет через обычный SMTP-сервер: Яндекс 360,
// Mail.ru для бизнеса, любой другой.
type SMTPSender struct {
	Addr string // host:port, например smtp.yandex.ru:587
	User string
	Pass string
	From string // адрес отправителя
	Name string // отображаемое имя отправителя
}

// smtpTimeout — на весь разговор с почтовым сервером.
//
// Без него зависшее соединение остановит воркер навсегда: net/smtp
// своих таймаутов не имеет, а «сервер молчит» — обычное дело.
const smtpTimeout = 30 * time.Second

func (s SMTPSender) Send(ctx context.Context, m Message) error {
	if err := checkHeaders(m); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(s.Addr)
	if err != nil {
		return fmt.Errorf("адрес SMTP должен быть host:port: %w", err)
	}

	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", s.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Один дедлайн на всю сессию: и на приветствие, и на передачу тела.
	if err := conn.SetDeadline(time.Now().Add(smtpTimeout)); err != nil {
		return err
	}

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()

	// STARTTLS: пароль от почтового ящика нельзя отдавать открытым
	// текстом. Если сервер шифрование не поддерживает — не отправляем
	// вообще, это неправильно настроенный сервер.
	ok, _ := c.Extension("STARTTLS")
	if !ok {
		return errors.New("SMTP-сервер не поддерживает STARTTLS")
	}
	if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
		return err
	}
	if s.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.User, s.Pass, host)); err != nil {
			return err
		}
	}

	if err := c.Mail(s.From); err != nil {
		return err
	}
	if err := c.Rcpt(m.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(s.build(m))); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// build собирает письмо целиком: заголовки, пустая строка, тело.
//
// Кириллица требует аккуратности. Тема письма — только ASCII по стандарту,
// поэтому русский текст кодируется в =?UTF-8?...?=; тело помечаем
// charset=utf-8, иначе получатель увидит кракозябры. Строки разделяются
// именно \r\n — так требует протокол.
func (s SMTPSender) build(m Message) string {
	from := s.From
	if s.Name != "" {
		from = fmt.Sprintf("%s <%s>", mime.QEncoding.Encode("utf-8", s.Name), s.From)
	}
	headers := []string{
		"From: " + from,
		"To: " + m.To,
		"Subject: " + mime.QEncoding.Encode("utf-8", m.Subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		`Content-Type: text/plain; charset="utf-8"`,
		"Content-Transfer-Encoding: 8bit",
	}
	body := strings.ReplaceAll(strings.ReplaceAll(m.Body, "\r\n", "\n"), "\n", "\r\n")
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body + "\r\n"
}

func checkHeaders(m Message) error {
	if strings.ContainsAny(m.To, "\r\n") || strings.ContainsAny(m.Subject, "\r\n") {
		return ErrBadAddress
	}
	if !strings.Contains(m.To, "@") {
		return ErrBadAddress
	}
	return nil
}
