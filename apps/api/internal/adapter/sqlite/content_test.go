package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"alsace.reeldev.jp/apps/api/internal/usecase/content"
)

func TestContentStoreTexts(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	st := NewContentStore(db)
	at := time.Date(2026, 12, 3, 1, 2, 3, 456, time.UTC)

	if err := st.PutText(ctx, content.StoredText{Key: "b", Value: "旧", UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	// 同じキーへの保存は上書き(upsert)
	if err := st.PutText(ctx, content.StoredText{Key: "b", Value: "新", UpdatedAt: at.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutText(ctx, content.StoredText{Key: "a", Value: "A", UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}

	got, err := st.ListTexts(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got[0].Key != "a" || got[1].Key != "b" || got[1].Value != "新" || !got[1].UpdatedAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("got = %+v", got)
	}

	if err := st.DeleteText(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	// 存在しないキーの削除はエラーにならない
	if err := st.DeleteText(ctx, "a"); err != nil {
		t.Fatalf("2 回目の削除: %v", err)
	}
	if got, _ := st.ListTexts(ctx); len(got) != 1 {
		t.Fatalf("削除後 = %+v", got)
	}
}

func TestContentStorePages(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	st := NewContentStore(db)
	at := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

	if _, err := st.GetPage(ctx, "about"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("未保存: want ErrNotFound, got %v", err)
	}

	p := content.StoredPage{Slug: "about", Title: "題", Body: "## 本文\n日本語 'quote' \"dq\" ; --", UpdatedAt: at}
	if err := st.PutPage(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.Title = "新題"
	if err := st.PutPage(ctx, p); err != nil {
		t.Fatal(err)
	}

	got, err := st.GetPage(ctx, "about")
	if err != nil || got.Title != "新題" || got.Body != p.Body || !got.UpdatedAt.Equal(at) {
		t.Fatalf("got = %+v, %v", got, err)
	}
	list, _ := st.ListPages(ctx)
	if len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}

	if err := st.DeletePage(ctx, "about"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPage(ctx, "about"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("削除後: %v", err)
	}
}
