package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

// ProjectStore は project.Store の SQLite 実装。
type ProjectStore struct{ db *sql.DB }

var _ project.Store = (*ProjectStore)(nil)

func NewProjectStore(db *sql.DB) *ProjectStore { return &ProjectStore{db: db} }

const projectColumns = `slug, title, summary, status, stack, body_md, sort_order, published, updated_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanProject(r rowScanner) (project.Project, error) {
	var p project.Project
	var status, at string
	var published int
	if err := r.Scan(&p.Slug, &p.Title, &p.Summary, &status, &p.Stack, &p.Body, &p.Order, &published, &at); err != nil {
		return project.Project{}, err
	}
	p.Status = project.Status(status)
	p.Published = published != 0
	var err error
	p.UpdatedAt, err = parseTS(at)
	return p, err
}

func (s *ProjectStore) List(ctx context.Context) ([]project.Project, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+projectColumns+` FROM projects ORDER BY sort_order, slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []project.Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *ProjectStore) Get(ctx context.Context, slug string) (project.Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx,
		`SELECT `+projectColumns+` FROM projects WHERE slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return project.Project{}, project.ErrNotFound
	}
	return p, err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *ProjectStore) Create(ctx context.Context, p project.Project) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO projects (`+projectColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Slug, p.Title, p.Summary, string(p.Status), p.Stack, p.Body, p.Order, b2i(p.Published), ts(p.UpdatedAt))
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return project.ErrExists
	}
	return err
}

func (s *ProjectStore) Update(ctx context.Context, p project.Project) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE projects SET title = ?, summary = ?, status = ?, stack = ?, body_md = ?,
		   sort_order = ?, published = ?, updated_at = ? WHERE slug = ?`,
		p.Title, p.Summary, string(p.Status), p.Stack, p.Body, p.Order, b2i(p.Published), ts(p.UpdatedAt), p.Slug)
	if err != nil {
		return err
	}
	return mustAffectRow(res)
}

func (s *ProjectStore) Delete(ctx context.Context, slug string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE slug = ?`, slug)
	if err != nil {
		return err
	}
	return mustAffectRow(res)
}

func mustAffectRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return project.ErrNotFound
	}
	return nil
}
