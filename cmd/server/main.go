// Точка входа. Держим main маленьким: собрать зависимости, поднять сервер.
package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib" // драйвер postgres для database/sql
	"github.com/pressly/goose/v3"

	"readyice/db"
	"readyice/internal/store"
	"readyice/internal/web"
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

	// Миграции при старте: схема БД всегда соответствует запущенному коду.
	goose.SetBaseFS(db.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		log.Fatal(err)
	}
	if err := goose.Up(conn, "migrations"); err != nil {
		log.Fatal("миграции: ", err)
	}

	// Все маршруты (API + статика site_1) собираются в пакете web.
	handler := web.New(store.New(conn), "site_1")

	log.Printf("сервер запущен: http://localhost%s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}

// env возвращает переменную окружения или значение по умолчанию.
func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
