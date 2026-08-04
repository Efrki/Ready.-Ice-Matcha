// Точка входа. Держим main маленьким: собрать зависимости, поднять сервер.
package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // драйвер postgres для database/sql
	"github.com/pressly/goose/v3"

	"readyice/db"
	"readyice/internal/mail"
	"readyice/internal/store"
	"readyice/internal/web"
	"readyice/internal/worker"
)

// Настройки пула соединений к Postgres.
//
// Без явного лимита database/sql открывает соединения без счёта: при
// всплеске трафика Postgres упрётся в свой лимит (по умолчанию около 100
// на весь сервер) и начнёт отказывать раньше, чем ляжет Go. Лучше держать
// очередь у себя: запросы подождут свободное соединение, а не свалят БД.
const (
	dbMaxOpenConns = 25
	dbMaxIdleConns = 25
	// Соединения не живут вечно: так переживаем перезапуск Postgres и
	// не копим на его стороне долгие сессии.
	dbConnMaxLifetime = 30 * time.Minute
	dbConnMaxIdleTime = 5 * time.Minute
)

// Таймауты HTTP-сервера. По умолчанию их нет вообще, и одно медленное
// соединение может висеть бесконечно, занимая горутину и память
// (так работает атака slowloris).
const (
	readHeaderTimeout = 5 * time.Second  // на получение заголовков запроса
	readTimeout       = 15 * time.Second // на весь запрос вместе с телом
	writeTimeout      = 30 * time.Second // на формирование и отдачу ответа
	idleTimeout       = 60 * time.Second // сколько держим keep-alive без запросов
	shutdownTimeout   = 15 * time.Second // сколько ждём завершения текущих запросов
)

func main() {
	addr := env("ADDR", ":8080")
	// Без пользователя/пароля в DSN pgx возьмёт текущего пользователя ОС —
	// то, что нужно для локального Postgres из Homebrew.
	dsn := env("DATABASE_URL", "postgres://localhost:5432/readyice?sslmode=disable")

	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	conn.SetMaxOpenConns(dbMaxOpenConns)
	conn.SetMaxIdleConns(dbMaxIdleConns)
	conn.SetConnMaxLifetime(dbConnMaxLifetime)
	conn.SetConnMaxIdleTime(dbConnMaxIdleTime)

	// sql.Open соединение не устанавливает — только готовит пул. Проверяем
	// связь явно, чтобы упасть на старте с понятным текстом, а не на первом
	// запросе пользователя.
	pingCtx, cancelPing := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelPing()
	if err := conn.PingContext(pingCtx); err != nil {
		log.Fatal("нет связи с базой данных: ", err)
	}

	// Миграции при старте: схема БД всегда соответствует запущенному коду.
	goose.SetBaseFS(db.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		log.Fatal(err)
	}
	if err := goose.Up(conn, "migrations"); err != nil {
		log.Fatal("миграции: ", err)
	}

	st := store.New(conn)

	// Все маршруты (API + статика site_1) собираются в пакете web.
	handler := web.New(st, "site_1")

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    1 << 20, // 1 МБ заголовков хватит любому браузеру
	}

	// Ctrl+C в терминале — это SIGINT, systemd и docker при остановке шлют
	// SIGTERM. Ловим оба: ctx закроется, когда придёт любой из них.
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	// Фоновый воркер: письма из очереди и дела по расписанию. Он в том же
	// процессе, поэтому останавливается тем же сигналом, что и сервер.
	bg := worker.New(st, sender(), env("SITE_URL", "http://localhost"+addr))
	workerStopped := make(chan struct{})
	go func() {
		defer close(workerStopped)
		bg.Run(ctx)
	}()

	// Сервер слушает в отдельной горутине, а main ждёт сигнала остановки.
	serverFailed := make(chan error, 1)
	go func() {
		log.Printf("сервер запущен: http://localhost%s", addr)
		// После Shutdown ListenAndServe возвращает ErrServerClosed — это
		// штатное завершение, а не ошибка.
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverFailed <- err
		}
	}()

	select {
	case err := <-serverFailed:
		log.Fatal("сервер не смог слушать порт: ", err)
	case <-ctx.Done():
	}

	// Плавная остановка: новые соединения не принимаем, текущие запросы
	// доделываем. Когда появятся платежи, это разница между «заказ сохранён»
	// и «деньги списали, а заказа нет».
	log.Print("останавливаемся, доделываем текущие запросы…")
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Print("не все запросы успели завершиться: ", err)
	}

	// Ждём воркер: он мог быть в середине отправки письма. Не дождались —
	// не беда, задача вернётся в очередь сама (аренда в outbox), но
	// подождать честнее, чем оборвать на полуслове.
	select {
	case <-workerStopped:
	case <-shutdownCtx.Done():
		log.Print("воркер не успел завершить задачу — она вернётся в очередь")
	}
	log.Print("сервер остановлен")
}

// sender выбирает, как отправлять письма. Без переменной SMTP_ADDR они
// уходят в лог: локально почтовых доступов нет, а проверять очередь,
// шаблоны и повторы нужно уже сейчас.
//
// Настройки берём из окружения, а не из файла в репозитории: пароль
// от почтового ящика не должен попадать в git.
func sender() mail.Sender {
	addr := os.Getenv("SMTP_ADDR")
	if addr == "" {
		log.Print("SMTP не настроен — письма пишутся в лог (SMTP_ADDR пуста)")
		return mail.LogSender{}
	}
	from := env("MAIL_FROM", os.Getenv("SMTP_USER"))
	log.Printf("почта: отправляем через %s от имени %s", addr, from)
	return mail.SMTPSender{
		Addr: addr,
		User: os.Getenv("SMTP_USER"),
		Pass: os.Getenv("SMTP_PASS"),
		From: from,
		Name: env("MAIL_FROM_NAME", "Ready. Matcha Ice"),
	}
}

// env возвращает переменную окружения или значение по умолчанию.
func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
