package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"alsace.reeldev.jp/apps/api/internal/usecase/content"
)

// ContentStore は content.Store の SQLite 実装。
type ContentStore struct{ db *sql.DB }

var _ content.Store = (*ContentStore)(nil)

func NewContentStore(db *sql.DB) *ContentStore { return &ContentStore{db: db} }

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTS(s string) (time.Time, error) { return time.Parse(time.RFC3339Nano, s) }

func (s *ContentStore) ListTexts(ctx context.Context) ([]content.StoredText, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value, updated_at FROM site_texts ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []content.StoredText
	for rows.Next() {
		var t content.StoredText
		var at string
		if err := rows.Scan(&t.Key, &t.Value, &at); err != nil {
			return nil, err
		}
		if t.UpdatedAt, err = parseTS(at); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *ContentStore) PutText(ctx context.Context, t content.StoredText) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO site_texts (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		t.Key, t.Value, ts(t.UpdatedAt))
	return err
}

func (s *ContentStore) DeleteText(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM site_texts WHERE key = ?`, key)
	return err
}

func (s *ContentStore) ListPages(ctx context.Context) ([]content.StoredPage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug, title, body_md, updated_at FROM pages ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []content.StoredPage
	for rows.Next() {
		var p content.StoredPage
		var at string
		if err := rows.Scan(&p.Slug, &p.Title, &p.Body, &at); err != nil {
			return nil, err
		}
		if p.UpdatedAt, err = parseTS(at); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *ContentStore) GetPage(ctx context.Context, slug string) (content.StoredPage, error) {
	var p content.StoredPage
	var at string
	err := s.db.QueryRowContext(ctx,
		`SELECT slug, title, body_md, updated_at FROM pages WHERE slug = ?`, slug,
	).Scan(&p.Slug, &p.Title, &p.Body, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return content.StoredPage{}, content.ErrNotFound
	}
	if err != nil {
		return content.StoredPage{}, err
	}
	if p.UpdatedAt, err = parseTS(at); err != nil {
		return content.StoredPage{}, err
	}
	return p, nil
}

func (s *ContentStore) PutPage(ctx context.Context, p content.StoredPage) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO pages (slug, title, body_md, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(slug) DO UPDATE SET
		   title = excluded.title, body_md = excluded.body_md, updated_at = excluded.updated_at`,
		p.Slug, p.Title, p.Body, ts(p.UpdatedAt))
	return err
}

func (s *ContentStore) DeletePage(ctx context.Context, slug string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pages WHERE slug = ?`, slug)
	return err
}
