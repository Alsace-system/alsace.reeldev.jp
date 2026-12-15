package project_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

type memStore struct {
	mu sync.Mutex
	m  map[string]project.Project
}

func newMem() *memStore { return &memStore{m: map[string]project.Project{}} }

func (s *memStore) List(context.Context) ([]project.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]project.Project, 0, len(s.m))
	for _, p := range s.m {
		out = append(out, p)
	}
	return out, nil
}
func (s *memStore) Get(_ context.Context, slug string) (project.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.m[slug]
	if !ok {
		return project.Project{}, project.ErrNotFound
	}
	return p, nil
}
func (s *memStore) Create(_ context.Context, p project.Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[p.Slug]; ok {
		return project.ErrExists
	}
	s.m[p.Slug] = p
	return nil
}
func (s *memStore) Update(_ context.Context, p project.Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[p.Slug]; !ok {
		return project.ErrNotFound
	}
	s.m[p.Slug] = p
	return nil
}
func (s *memStore) Delete(_ context.Context, slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[slug]; !ok {
		return project.ErrNotFound
	}
	delete(s.m, slug)
	return nil
}

func valid() project.Input {
	return project.Input{
		Slug: "alsace-site", Title: "alsace.reeldev.jp", Summary: "公式サイト。",
		Status: "ACTIVE", Stack: "Go + Astro", Body: "## 概要\n\n本文", Order: 1, Published: true,
	}
}

func TestCreateAndGet(t *testing.T) {
	ctx := context.Background()
	svc := project.New(newMem())

	p, err := svc.Create(ctx, valid())
	if err != nil {
		t.Fatal(err)
	}
	if p.UpdatedAt.IsZero() || p.UpdatedAt.Location().String() != "UTC" {
		t.Errorf("UpdatedAt = %v", p.UpdatedAt)
	}
	got, err := svc.Get(ctx, "alsace-site")
	if err != nil || got.Title != "alsace.reeldev.jp" || got.Status != project.StatusActive || !got.Published {
		t.Fatalf("got %+v, %v", got, err)
	}

	if _, err := svc.Create(ctx, valid()); !errors.Is(err, project.ErrExists) {
		t.Errorf("重複: got %v", err)
	}
}

func TestValidation(t *testing.T) {
	ctx := context.Background()
	svc := project.New(newMem())

	mod := func(f func(*project.Input)) project.Input { in := valid(); f(&in); return in }
	cases := map[string]project.Input{
		"スラッグ空":        mod(func(i *project.Input) { i.Slug = "" }),
		"スラッグに大文字":     mod(func(i *project.Input) { i.Slug = "Bad" }),
		"スラッグに空白":      mod(func(i *project.Input) { i.Slug = "a b" }),
		"スラッグに /":      mod(func(i *project.Input) { i.Slug = "a/b" }),
		"スラッグが長い":      mod(func(i *project.Input) { i.Slug = strings.Repeat("a", 64) }),
		"予約済みスラッグ":     mod(func(i *project.Input) { i.Slug = "new" }),
		"タイトル空":        mod(func(i *project.Input) { i.Title = "  " }),
		"タイトルが長い":      mod(func(i *project.Input) { i.Title = strings.Repeat("あ", 101) }),
		"タイトルに改行":      mod(func(i *project.Input) { i.Title = "a\nb" }),
		"概要空":          mod(func(i *project.Input) { i.Summary = "" }),
		"概要が長い":        mod(func(i *project.Input) { i.Summary = strings.Repeat("あ", 301) }),
		"使用技術が長い":      mod(func(i *project.Input) { i.Stack = strings.Repeat("a", 101) }),
		"状態が不正":        mod(func(i *project.Input) { i.Status = "UNKNOWN" }),
		"表示順が負":        mod(func(i *project.Input) { i.Order = -1 }),
		"表示順が大きすぎる":    mod(func(i *project.Input) { i.Order = project.MaxOrder + 1 }),
		"詳細が大きすぎる":     mod(func(i *project.Input) { i.Body = strings.Repeat("a", project.MaxBodyBytes+1) }),
		"詳細に制御文字":      mod(func(i *project.Input) { i.Body = "a\x00b" }),
	}
	for name, in := range cases {
		_, err := svc.Create(ctx, in)
		if !errors.Is(err, project.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
			continue
		}
		if project.Message(err) == "" {
			t.Errorf("%s: 利用者向けの説明が空", name)
		}
	}

	// 任意項目は空でよい。詳細の改行とタブは使える。CRLF は LF に揃う
	in := valid()
	in.Stack, in.Body = "", "a\r\n\tb"
	p, err := svc.Create(ctx, in)
	if err != nil || p.Stack != "" || p.Body != "a\n\tb" {
		t.Errorf("任意項目: %+v, %v", p, err)
	}
}

func TestMessage(t *testing.T) {
	if project.Message(project.ErrExists) == "" || project.Message(project.ErrLimit) == "" {
		t.Error("説明が空")
	}
	if project.Message(errors.New("other")) != "" || project.Message(project.ErrNotFound) != "" {
		t.Error("無関係なエラーに説明を付けた")
	}
}

func TestUpdateAndDelete(t *testing.T) {
	ctx := context.Background()
	svc := project.New(newMem())
	if _, err := svc.Update(ctx, valid()); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("未作成の更新: %v", err)
	}
	_, _ = svc.Create(ctx, valid())

	in := valid()
	in.Title, in.Published = "新しい題", false
	if _, err := svc.Update(ctx, in); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.Get(ctx, "alsace-site"); p.Title != "新しい題" || p.Published {
		t.Fatalf("更新されていない: %+v", p)
	}

	// 更新で不正な入力は、保存されない
	in.Title = ""
	if _, err := svc.Update(ctx, in); !errors.Is(err, project.ErrInvalid) {
		t.Fatalf("不正な更新: %v", err)
	}

	if err := svc.Delete(ctx, "alsace-site"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, "alsace-site"); !errors.Is(err, project.ErrNotFound) {
		t.Errorf("2 回目の削除: %v", err)
	}
	if err := svc.Delete(ctx, "../etc"); !errors.Is(err, project.ErrNotFound) {
		t.Errorf("不正なスラッグの削除: %v", err)
	}
}

func TestListOrderAndPublished(t *testing.T) {
	ctx := context.Background()
	svc := project.New(newMem())
	for _, c := range []struct {
		slug  string
		order int
		pub   bool
	}{{"c", 10, true}, {"a", 10, true}, {"b", 1, false}, {"d", 5, true}} {
		in := valid()
		in.Slug, in.Order, in.Published = c.slug, c.order, c.pub
		if _, err := svc.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	slugs := func(ps []project.Project) string {
		var s []string
		for _, p := range ps {
			s = append(s, p.Slug)
		}
		return strings.Join(s, ",")
	}
	all, _ := svc.List(ctx)
	if got := slugs(all); got != "b,d,a,c" { // 表示順 → 同順位はスラッグ順
		t.Errorf("List = %s", got)
	}
	pub, _ := svc.ListPublished(ctx)
	if got := slugs(pub); got != "d,a,c" {
		t.Errorf("ListPublished = %s", got)
	}

	if _, err := svc.GetPublished(ctx, "b"); !errors.Is(err, project.ErrNotFound) {
		t.Errorf("非公開は見つからない扱い: %v", err)
	}
	if _, err := svc.GetPublished(ctx, "a"); err != nil {
		t.Errorf("公開中: %v", err)
	}
}

func TestLimit(t *testing.T) {
	ctx := context.Background()
	svc := project.New(newMem())
	for i := 0; i < project.MaxProjects; i++ {
		in := valid()
		in.Slug = "p" + strings.Repeat("x", 0) + string(rune('a'+i/26)) + string(rune('a'+i%26))
		if _, err := svc.Create(ctx, in); err != nil {
			t.Fatalf("%d 件目: %v", i+1, err)
		}
	}
	in := valid()
	in.Slug = "over"
	if _, err := svc.Create(ctx, in); !errors.Is(err, project.ErrLimit) {
		t.Fatalf("上限超過: %v", err)
	}
}
