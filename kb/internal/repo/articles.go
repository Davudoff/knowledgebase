package repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Articles struct{ pool *pgxpool.Pool }

func NewArticles(pool *pgxpool.Pool) *Articles { return &Articles{pool: pool} }

const tagsAgg = `COALESCE(array_agg(t.name ORDER BY t.name) FILTER (WHERE t.name IS NOT NULL), '{}')`

func (r *Articles) List(ctx context.Context, f ListFilter) ([]Article, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	rows, err := ctx.Value("tx").(pgx.Tx).Query(ctx, `
		SELECT a.id, a.title, a.category_id, COALESCE(c.name, ''), a.created_at, a.updated_at, `+tagsAgg+`
		FROM articles a
		LEFT JOIN categories c    ON c.id = a.category_id
		LEFT JOIN article_tags at ON at.article_id = a.id
		LEFT JOIN tags t          ON t.id = at.tag_id
		WHERE (a.category_id IS NULL OR a.category_id IN (SELECT id FROM categories WHERE allowed(id,false))) AND ($1::bigint IS NULL OR a.category_id = $1)
		  AND ($2::text = '' OR EXISTS (
		        SELECT 1 FROM article_tags x JOIN tags y ON y.id = x.tag_id
		        WHERE x.article_id = a.id AND y.name = $2))
		GROUP BY a.id, c.name
		ORDER BY a.updated_at DESC
		LIMIT $3 OFFSET $4`, f.CategoryID, f.Tag, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Article
	for rows.Next() {
		var a Article
		if err := rows.Scan(&a.ID, &a.Title, &a.CategoryID, &a.CategoryName, &a.CreatedAt, &a.UpdatedAt, &a.Tags); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Articles) Get(ctx context.Context, id int64) (Article, error) {
	var a Article
	err := ctx.Value("tx").(pgx.Tx).QueryRow(ctx, `
		SELECT a.id, a.title, a.body_md, a.category_id, COALESCE(c.name, ''), a.created_at, a.updated_at, `+tagsAgg+`
		FROM articles a
		LEFT JOIN categories c    ON c.id = a.category_id
		LEFT JOIN article_tags at ON at.article_id = a.id
		LEFT JOIN tags t          ON t.id = at.tag_id
		WHERE a.id = $1
		GROUP BY a.id, c.name`, id).
		Scan(&a.ID, &a.Title, &a.BodyMD, &a.CategoryID, &a.CategoryName, &a.CreatedAt, &a.UpdatedAt, &a.Tags)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func (r *Articles) Create(ctx context.Context, in ArticleInput) (int64, error) {
	tx, err := ctx.Value("tx").(pgx.Tx).Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var id int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO articles (title, body_md, category_id) VALUES ($1, $2, $3) RETURNING id`,
		in.Title, in.BodyMD, in.CategoryID).Scan(&id); err != nil {
		return 0, err
	}
	if err := setTags(ctx, tx, id, in.Tags); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

func (r *Articles) Update(ctx context.Context, id int64, in ArticleInput) error {
	tx, err := ctx.Value("tx").(pgx.Tx).Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx,
		`UPDATE articles SET title = $2, body_md = $3, category_id = $4, updated_at = now() WHERE id = $1`,
		id, in.Title, in.BodyMD, in.CategoryID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := setTags(ctx, tx, id, in.Tags); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Articles) Delete(ctx context.Context, id int64) error {
	_, err := ctx.Value("tx").(pgx.Tx).Exec(ctx, `DELETE FROM articles WHERE id = $1`, id)
	return err
}

// Search — полнотекстовый поиск с ранжированием и подсвеченным фрагментом.
func (r *Articles) Search(ctx context.Context, query string, limit, offset int) ([]Article, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := ctx.Value("tx").(pgx.Tx).Query(ctx, `
		WITH q AS (SELECT websearch_to_tsquery('russian', $1) AS tsq)
		SELECT a.id, a.title, COALESCE(c.name, ''), a.updated_at,
		       ts_headline('russian', a.body_md, q.tsq,
		                   'StartSel=<mark>, StopSel=</mark>, MaxWords=30, MinWords=12') AS snippet,
		       `+tagsAgg+`
		FROM articles a
		CROSS JOIN q
		LEFT JOIN categories c    ON c.id = a.category_id
		LEFT JOIN article_tags at ON at.article_id = a.id
		LEFT JOIN tags t          ON t.id = at.tag_id
		WHERE NOT a.archived AND (a.category_id IS NULL OR a.category_id IN (SELECT id FROM categories WHERE allowed(id,false))) AND a.search_vector @@ q.tsq
		GROUP BY a.id, c.name, q.tsq
		ORDER BY ts_rank(a.search_vector, q.tsq) DESC, a.updated_at DESC
		, a.id DESC LIMIT $2 OFFSET $3`, query, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Article
	for rows.Next() {
		var a Article
		if err := rows.Scan(&a.ID, &a.Title, &a.CategoryName, &a.UpdatedAt, &a.Snippet, &a.Tags); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func setTags(ctx context.Context, tx pgx.Tx, articleID int64, tags []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM article_tags WHERE article_id = $1`, articleID); err != nil {
		return err
	}
	for _, name := range tags {
		var tagID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO tags (name) VALUES ($1)
			 ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
			 RETURNING id`, name).Scan(&tagID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO article_tags (article_id, tag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			articleID, tagID); err != nil {
			return err
		}
	}
	// теги, не привязанные ни к одной статье, больше не нужны
	_, err := tx.Exec(ctx, `DELETE FROM tags WHERE NOT EXISTS (SELECT 1 FROM article_tags WHERE tag_id = tags.id)`)
	return err
}
