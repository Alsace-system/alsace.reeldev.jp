package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/usecase/audit"
)

func openTemp(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "sub", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestLoadMigrationsAreContiguous(t *testing.T) {
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) == 0 {
		t.Fatal("マイグレーションが 1 つも無い")
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)

	for i := 0; i < 3; i++ {
		if err := Migrate(ctx, db); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}

	ms, _ := loadMigrations()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(ms) {
		t.Fatalf("applied = %d, want %d", n, len(ms))
	}
	if _, err := db.Exec(`SELECT 1 FROM audit_log LIMIT 1`); err != nil {
		t.Fatalf("audit_log が無い: %v", err)
	}
}

func TestMigrateRejectsNewerDatabase(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations VALUES (999, 'future', '2030-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	err := Migrate(ctx, db)
	if err == nil || !strings.Contains(err.Error(), "新しい") {
		t.Fatalf("want newer-schema error, got %v", err)
	}
}

func TestMigrateRejectsRenamedMigration(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET name = 'other' WHERE version = 1`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err == nil {
		t.Fatal("名前の不一致を検出すべき")
	}
}

func TestPragmasAreApplied(t *testing.T) {
	db := openTemp(t)

	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode = %q", mode)
	}
	var fk int
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d", fk)
	}
}

func TestAuditRoundTrip(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	svc := audit.New(NewAuditStore(db))

	for _, action := range []string{"login.failure", "login.success", "announcement.publish"} {
		if err := svc.Record(ctx, audit.Entry{
			Actor: "admin", Action: action, Target: "t", RemoteIP: "203.0.113.1", RequestID: "req-1",
		}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := svc.Recent(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Action != "announcement.publish" || got[1].Action != "login.success" {
		t.Fatalf("got = %+v", got)
	}
	if got[0].At.IsZero() || got[0].RemoteIP != "203.0.113.1" || got[0].RequestID != "req-1" {
		t.Fatalf("got[0] = %+v", got[0])
	}
}

func TestChecker(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)
	c := NewChecker(db)

	if c.Name() != "sqlite" {
		t.Fatalf("name = %q", c.Name())
	}
	if err := c.Check(ctx); err != nil {
		t.Fatalf("開いている DB: %v", err)
	}
	_ = db.Close()
	if err := c.Check(ctx); err == nil {
		t.Fatal("閉じた DB はエラーになるべき")
	}
}
