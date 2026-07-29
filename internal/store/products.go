package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
)

// pgMap умеет конвертировать типы Postgres (например text[]) в типы Go —
// database/sql сам по себе массивы не понимает.
var pgMap = pgtype.NewMap()

type Product struct {
	ID           int64    `json:"-"` // наружу отдаём slug, id — внутреннее дело БД
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Tags         []string `json:"tags"`
	Description  string   `json:"description"`
	Composition  string   `json:"composition"`
	PackageInfo  string   `json:"package_info"`
	StorageInfo  string   `json:"storage_info"`
	PriceKopecks int      `json:"price_kopecks"`
	ImagePath    string   `json:"image_path"`
	Badge        string   `json:"badge,omitempty"`
}

// Products возвращает активные товары в порядке витрины.
func (s *Store) Products(ctx context.Context) ([]Product, error) {
	const q = `
		SELECT id, slug, name, tags, description, composition, package_info,
		       storage_info, price_kopecks, image_path, coalesce(badge, '')
		FROM products
		WHERE is_active
		ORDER BY sort_order, id`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	products := []Product{} // не nil: пустой каталог сериализуется в JSON как [], а не null
	for rows.Next() {
		var p Product
		err := rows.Scan(&p.ID, &p.Slug, &p.Name, pgMap.SQLScanner(&p.Tags),
			&p.Description, &p.Composition, &p.PackageInfo, &p.StorageInfo,
			&p.PriceKopecks, &p.ImagePath, &p.Badge)
		if err != nil {
			return nil, err
		}
		products = append(products, p)
	}
	return products, rows.Err()
}
