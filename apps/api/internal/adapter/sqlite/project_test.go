package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

func sameProject(a, b project.Project) bool {
	timesEqual := a.UpdatedAt.Equal(b.UpdatedAt)
	a.UpdatedAt, b.UpdatedAt = time.Time{}, time.Time{}
	return timesEqual && a == b
}

func TestProjectStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	st := NewProjectStore(db)
	at := time.Date(2026, 12, 8, 1, 2, 3, 456, time.UTC)

	p := project.Project{
		Slug: "alsace-site", Title: "題 'quote' \"dq\"", Summary: "概要; --", Status: project.StatusActive,
		Stack: "Go + Astro", Body: "## 本文\n日本語", Order: 5, Published: true, UpdatedAt: at,
	}
	if err := st.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := st.Create(ctx, p); !errors.Is(err, project.ErrExists) {
		t.Fatalf("重複: want ErrExists, got %v", err)
	}

	got, err := st.Get(ctx, "alsace-site")
	if err != nil {
		t.Fatal(err)
	}
	if !sameProject(got, p) {
		t.Fatalf("往復で内容が変わった:\n got %+v\nwant %+v", got, p)
	}

	p.Title, p.Published, p.Order = "更新後", false, 1
	p.UpdatedAt = at.Add(time.Hour)
	if err := st.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Get(ctx, "alsace-site"); !sameProject(got, p) {
		t.Fatalf("更新されていない: %+v", got)
	}

	other := p
	other.Slug, other.Order = "another", 0
	if err := st.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	list, err := st.List(ctx)
	if err != nil || len(list) != 2 || list[0].Slug != "another" { // 表示順(0 → 1)
		t.Fatalf("list = %+v, %v", list, err)
	}

	if err := st.Delete(ctx, "alsace-site"); err != nil {
		t.Fatal(err)
	}
	if err := st.Delete(ctx, "alsace-site"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("2 回目の削除: %v", err)
	}
	if _, err := st.Get(ctx, "alsace-site"); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("削除後の取得: %v", err)
	}
	if err := st.Update(ctx, p); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("存在しないものの更新: %v", err)
	}
}
