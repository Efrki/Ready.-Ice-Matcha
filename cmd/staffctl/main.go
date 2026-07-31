// staffctl — выдача ролей из командной строки.
//
// Нужен ровно для одной задачи: назначить первого администратора.
// Дальше найм идёт через панель — приглашением. Классическая проблема
// курицы и яйца: чтобы пригласить сотрудника, нужен админ, а первого
// админа пригласить некому.
//
// Доступ к этой утилите = доступ к серверу и базе. Поэтому она не
// спрашивает пароль: у того, кто может её запустить, и так есть всё.
//
// Примеры:
//
//	go run ./cmd/staffctl -list
//	go run ./cmd/staffctl -email kirill@example.com -role admin
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"readyice/internal/store"
)

func main() {
	log.SetFlags(0)

	var (
		list  = flag.Bool("list", false, "показать сотрудников")
		email = flag.String("email", "", "почта пользователя")
		role  = flag.String("role", "", "роль: support, warehouse, admin, customer")
	)
	flag.Parse()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://localhost:5432/readyice?sslmode=disable"
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatal("нет связи с базой данных: ", err)
	}
	st := store.New(db)

	switch {
	case *list:
		printStaff(ctx, st)
	case *email != "" && *role != "":
		grant(ctx, st, strings.TrimSpace(*email), *role)
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func grant(ctx context.Context, st *store.Store, email, role string) {
	if role != store.RoleCustomer && !store.IsAssignableRole(role) {
		log.Fatalf("неизвестная роль %q; допустимые: support, warehouse, admin, customer", role)
	}
	id, err := st.UserIDByEmail(ctx, email)
	if errors.Is(err, store.ErrNotFound) {
		log.Fatalf("пользователь %s не найден — пусть сначала зарегистрируется на сайте", email)
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := st.SetUserRole(ctx, id, role); err != nil {
		if errors.Is(err, store.ErrLastAdmin) {
			log.Fatal("это последний администратор — сначала назначьте другого")
		}
		log.Fatal(err)
	}
	fmt.Printf("%s: роль %s\n", email, role)
}

func printStaff(ctx context.Context, st *store.Store) {
	staff, err := st.StaffList(ctx)
	if err != nil {
		log.Fatal(err)
	}
	if len(staff) == 0 {
		fmt.Println("сотрудников нет — назначьте первого администратора:")
		fmt.Println("  go run ./cmd/staffctl -email почта@example.com -role admin")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ИМЯ\tПОЧТА\tРОЛЬ\tСТАТУС")
	for _, m := range staff {
		status := "работает"
		if !m.IsActive {
			status = "уволен"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", m.Name, m.Email, m.Role, status)
	}
	w.Flush()
}
