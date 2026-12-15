// Package sqlite は SQLite(modernc.org/sqlite、CGO 不要)による保存の実装。
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // database/sql ドライバ("sqlite")
)

// Open は path の DB を開く。親ディレクトリが無ければ作る。
//
// 設定の意図:
//   - WAL: 読み取りが書き込みを妨げない
//   - busy_timeout: 書き込みの衝突時に即エラーにせず、5 秒まで待つ
//   - foreign_keys: 外部キー制約を有効にする(SQLite は既定で無効)
//   - _txlock=immediate: トランザクション開始時に書き込みロックを取り、
//     途中で SQLITE_BUSY になるのを避ける
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("DB のディレクトリを作れません: %w", err)
	}

	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	dsn := "file:" + filepath.ToSlash(path) + "?" + q.Encode()

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("DB に接続できません: %w", err)
	}
	return db, nil
}

// Checker は health.Checker を実装し、DB の疎通を readiness に反映する。
type Checker struct{ db *sql.DB }

func NewChecker(db *sql.DB) *Checker { return &Checker{db: db} }

func (*Checker) Name() string { return "sqlite" }

func (c *Checker) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return c.db.PingContext(ctx)
}
