// stockctl — приёмка товара на склад из командной строки.
//
// Пока у сотрудников нет веб-панели (это пункт 5 дорожной карты), склад
// заводится этой утилитой. Она нарочно маленькая: любая приёмка проходит
// через тот же store.AdjustStock, что потом будет дёргать и панель,
// и импорт из 1С. Логика хранится в одном месте, интерфейсов может быть много.
//
// Примеры:
//
//	go run ./cmd/stockctl -list
//	go run ./cmd/stockctl -slug matcha -receive 50 -doc "ТОРГ-12 №417"
//	go run ./cmd/stockctl -slug matcha -writeoff 3 -note "повреждена упаковка"
//	go run ./cmd/stockctl -slug matcha -recount 37
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"text/tabwriter"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"readyice/internal/store"
)

func main() {
	log.SetFlags(0)

	var (
		list     = flag.Bool("list", false, "показать остатки по всем товарам")
		slug     = flag.String("slug", "", "товар: matcha, coffee…")
		receive  = flag.Int("receive", 0, "принять на склад N штук")
		writeoff = flag.Int("writeoff", 0, "списать N штук (брак, срок годности)")
		recount  = flag.Int("recount", -1, "инвентаризация: фактический остаток")
		doc      = flag.String("doc", "", "номер документа — защита от повторной приёмки")
		note     = flag.String("note", "", "комментарий в журнал")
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
		printLevels(ctx, st)
	case *slug == "":
		flag.Usage()
		os.Exit(2)
	case *receive > 0:
		adjust(ctx, st, *slug, *receive, store.ReasonReceipt, *doc, *note)
	case *writeoff > 0:
		adjust(ctx, st, *slug, -*writeoff, store.ReasonWriteoff, *doc, *note)
	case *recount >= 0:
		left, err := st.RecountStock(ctx, *slug, *recount, *note, nil)
		fail(err)
		fmt.Printf("%s: инвентаризация проведена, остаток %d\n", *slug, left)
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func adjust(ctx context.Context, st *store.Store, slug string, delta int, reason, doc, note string) {
	left, err := st.AdjustStock(ctx, store.StockChange{
		Slug:       slug,
		Delta:      delta,
		Reason:     reason,
		Source:     store.SourceManual,
		ExternalID: doc,
		Note:       note,
	})
	fail(err)
	fmt.Printf("%s: %+d, остаток %d\n", slug, delta, left)
}

func printLevels(ctx context.Context, st *store.Store) {
	levels, err := st.StockLevels(ctx)
	fail(err)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SLUG\tТОВАР\tОСТАТОК\tУЧЁТ\tНА ВИТРИНЕ")
	for _, l := range levels {
		stock := fmt.Sprint(l.Stock)
		if !l.TrackStock {
			stock = "—" // склад для товара не ведётся
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
			l.Slug, l.Name, stock, yesNo(l.TrackStock), yesNo(l.IsActive))
	}
	w.Flush()
}

func yesNo(b bool) string {
	if b {
		return "да"
	}
	return "нет"
}

func fail(err error) {
	if err == nil {
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		log.Fatal("такого товара нет в каталоге")
	case errors.Is(err, store.ErrDuplicateMovement):
		log.Fatal("документ с таким номером уже проведён — остаток не изменён")
	default:
		log.Fatal(err)
	}
}
