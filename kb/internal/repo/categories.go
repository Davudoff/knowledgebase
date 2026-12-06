package repo

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Categories struct{ pool *pgxpool.Pool }

func NewCategories(pool *pgxpool.Pool) *Categories { return &Categories{pool: pool} }

func (r *Categories) List(ctx context.Context) ([]Category, error) {
	rows, err := ctx.Value("tx").(pgx.Tx).Query(ctx, `
		SELECT c.id, c.name, count(a.id)
		FROM categories c
		LEFT JOIN articles a ON a.category_id = c.id
		WHERE allowed(c.id,false) GROUP BY c.id
		ORDER BY c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Articles); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

var ErrCategoryExists = errors.New("category already exists")

func (r *Categories) Create(ctx context.Context, name string) error {
	result, err := ctx.Value("tx").(pgx.Tx).Exec(ctx, `INSERT INTO categories (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, name)
	if err == nil && result.RowsAffected() == 0 {
		return ErrCategoryExists
	}
	return err
}

func (r *Categories) Delete(ctx context.Context, id int64) error {
	_, err := ctx.Value("tx").(pgx.Tx).Exec(ctx, `DELETE FROM categories WHERE id = $1`, id)
	return err
}
