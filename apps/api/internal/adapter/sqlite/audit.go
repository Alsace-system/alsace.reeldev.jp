package sqlite

import (
	"context"
	"database/sql"
	"time"

	"alsace.reeldev.jp/apps/api/internal/usecase/audit"
)

// AuditStore は audit.Store の SQLite 実装。
type AuditStore struct{ db *sql.DB }

var _ audit.Store = (*AuditStore)(nil)

func NewAuditStore(db *sql.DB) *AuditStore { return &AuditStore{db: db} }

func (s *AuditStore) Append(ctx context.Context, e audit.Entry) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO audit_log (at, actor, action, target, remote_ip, request_id)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		e.At.UTC().Format(time.RFC3339Nano), e.Actor, e.Action, e.Target, e.RemoteIP, e.RequestID,
	)
	return err
}

func (s *AuditStore) Recent(ctx context.Context, limit int) ([]audit.Entry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, actor, action, target, remote_ip, request_id
		 FROM audit_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []audit.Entry
	for rows.Next() {
		var e audit.Entry
		var at string
		if err := rows.Scan(&at, &e.Actor, &e.Action, &e.Target, &e.RemoteIP, &e.RequestID); err != nil {
			return nil, err
		}
		if e.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
