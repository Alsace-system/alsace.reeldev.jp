package content_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/usecase/content"
)

type memStore struct {
	mu    sync.Mutex
	texts map[string]content.StoredText
	pages map[string]content.StoredPage
}

func newMemStore() *memStore {
	return &memStore{texts: map[string]content.StoredText{}, pages: map[string]content.StoredPage{}}
}

func (m *memStore) ListTexts(context.Context) ([]content.StoredText, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []content.StoredText
	for _, t := range m.texts {
		out = append(out, t)
	}
	return out, nil
}
func (m *memStore) PutText(_ context.Context, t content.StoredText) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.texts[t.Key] = t
	return nil
}
func (m *memStore) DeleteText(_ context.Context, k string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.texts, k)
	return nil
}
func (m *memStore) ListPages(context.Context) ([]content.StoredPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []content.StoredPage
	for _, p := range m.pages {
		out = append(out, p)
	}
	return out, nil
}
func (m *memStore) GetPage(_ context.Context, slug string) (content.StoredPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pages[slug]
	if !ok {
		return content.StoredPage{}, content.ErrNotFound
	}
	return p, nil
}
func (m *memStore) PutPage(_ context.Context, p content.StoredPage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pages[p.Slug] = p
	return nil
}
func (m *memStore) DeletePage(_ context.Context, slug string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pages, slug)
	return nil
}

func newService() (*content.Service, *memStore) {
	st := newMemStore()
	return content.New(st, []content.TextDef{
		{Key: "a.single", Label: "単行", Default: "既定A", MaxRunes: 10},
		{Key: "a.multi", Label: "複数行", Default: "既定B", MaxRunes: 50, Multiline: true},
		{Key: "a.nolimit", Label: "既定の上限", Default: "x"},
	}, []content.PageDef{
		{Slug: "p", Label: "P", DefaultTitle: "既定タイトル", DefaultBody: "既定の本文"},
	}), st
}

func TestRegistryDefaultsAreValid(t *testing.T) {
	ctx := context.Background()
	svc := content.New(newMemStore(), content.DefaultTexts(), content.DefaultPages())

	seen := map[string]bool{}
	for _, d := range content.DefaultTexts() {
		if d.Key == "" || d.Label == "" || d.Default == "" {
			t.Errorf("定義が不完全: %+v", d)
		}
		if seen[d.Key] {
			t.Errorf("キーが重複: %s", d.Key)
		}
		seen[d.Key] = true
		// 既定値を別の値に変えてから既定値に戻せる(= 既定値が検証を通る)
		if err := svc.SetText(ctx, d.Key, d.Default); err != nil {
			t.Errorf("%s: 既定値が自分の検証を通らない: %v", d.Key, err)
		}
	}
	for _, p := range content.DefaultPages() {
		if _, _, err := svc.ValidatePage(p.Slug, p.DefaultTitle, p.DefaultBody); err != nil {
			t.Errorf("%s: 既定のページが検証を通らない: %v", p.Slug, err)
		}
	}
}

func TestTextsReturnDefaultsThenOverrides(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService()

	texts, err := svc.Texts(ctx)
	if err != nil || len(texts) != 3 {
		t.Fatalf("texts = %d, %v", len(texts), err)
	}
	if texts[0].Value != "既定A" || texts[0].Customized {
		t.Fatalf("texts[0] = %+v", texts[0])
	}

	if err := svc.SetText(ctx, "a.single", "  新しい  "); err != nil {
		t.Fatal(err)
	}
	texts, _ = svc.Texts(ctx)
	if texts[0].Value != "新しい" || !texts[0].Customized || texts[0].UpdatedAt.IsZero() {
		t.Fatalf("texts[0] = %+v", texts[0])
	}
	// 定義の順序は保たれる
	if texts[1].Def.Key != "a.multi" {
		t.Fatalf("順序: %s", texts[1].Def.Key)
	}
}

func TestSetTextValidation(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService()

	cases := map[string]struct {
		key, val string
		want     error
	}{
		"未知のキー":      {"nope", "x", content.ErrUnknownKey},
		"空":          {"a.single", "   ", content.ErrInvalidValue},
		"長すぎる(文字数)": {"a.single", strings.Repeat("あ", 11), content.ErrInvalidValue},
		"単行に改行":      {"a.single", "a\nb", content.ErrInvalidValue},
		"制御文字":       {"a.single", "a\x00b", content.ErrInvalidValue},
		"複数行にも制御文字":  {"a.multi", "a\x07b", content.ErrInvalidValue},
		"既定の上限(200)": {"a.nolimit", strings.Repeat("a", 201), content.ErrInvalidValue},
	}
	for name, c := range cases {
		if err := svc.SetText(ctx, c.key, c.val); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}

	// 文字数で数える(バイト数ではない)。10 文字の日本語は通る
	if err := svc.SetText(ctx, "a.single", strings.Repeat("あ", 10)); err != nil {
		t.Errorf("10 文字: %v", err)
	}
	// 複数行は改行可、CRLF は LF に揃う
	if err := svc.SetText(ctx, "a.multi", "1行目\r\n2行目"); err != nil {
		t.Fatal(err)
	}
	texts, _ := svc.Texts(ctx)
	if texts[1].Value != "1行目\n2行目" {
		t.Errorf("value = %q", texts[1].Value)
	}
}

func TestMessageExtractsUserFacingText(t *testing.T) {
	svc, _ := newService()
	err := svc.SetText(context.Background(), "a.single", "")
	if msg := content.Message(err); !strings.Contains(msg, "空にはできません") || strings.Contains(msg, "invalid value") {
		t.Fatalf("message = %q", msg)
	}
	if content.Message(errors.New("other")) != "" {
		t.Fatal("無関係なエラーに説明を付けた")
	}
}

func TestSetTextEqualToDefaultRemovesOverride(t *testing.T) {
	ctx := context.Background()
	svc, st := newService()
	_ = svc.SetText(ctx, "a.single", "変更")
	if len(st.texts) != 1 {
		t.Fatal("保存されていない")
	}
	if err := svc.SetText(ctx, "a.single", "既定A"); err != nil {
		t.Fatal(err)
	}
	if len(st.texts) != 0 {
		t.Fatal("既定と同じ値なのに上書きが残っている")
	}
}

func TestResetText(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService()
	_ = svc.SetText(ctx, "a.single", "変更")
	if err := svc.ResetText(ctx, "a.single"); err != nil {
		t.Fatal(err)
	}
	texts, _ := svc.Texts(ctx)
	if texts[0].Customized || texts[0].Value != "既定A" {
		t.Fatalf("texts[0] = %+v", texts[0])
	}
	if err := svc.ResetText(ctx, "nope"); !errors.Is(err, content.ErrUnknownKey) {
		t.Fatalf("got %v", err)
	}
	// 保存が無い項目のリセットはエラーにならない
	if err := svc.ResetText(ctx, "a.single"); err != nil {
		t.Fatalf("2 回目: %v", err)
	}
}

func TestPageLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, st := newService()

	p, err := svc.Page(ctx, "p")
	if err != nil || p.Customized || p.Title != "既定タイトル" || p.Body != "既定の本文" {
		t.Fatalf("既定: %+v, %v", p, err)
	}

	if err := svc.SetPage(ctx, "p", " 新タイトル ", "新しい本文\r\n2行目"); err != nil {
		t.Fatal(err)
	}
	p, _ = svc.Page(ctx, "p")
	if !p.Customized || p.Title != "新タイトル" || p.Body != "新しい本文\n2行目" || p.UpdatedAt.IsZero() {
		t.Fatalf("保存後: %+v", p)
	}

	// 既定と同じ内容にすると、上書きが消える
	if err := svc.SetPage(ctx, "p", "既定タイトル", "既定の本文"); err != nil {
		t.Fatal(err)
	}
	if len(st.pages) != 0 {
		t.Fatal("既定と同じなのに上書きが残っている")
	}

	_ = svc.SetPage(ctx, "p", "変更", "変更")
	if err := svc.ResetPage(ctx, "p"); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.Page(ctx, "p"); p.Customized {
		t.Fatal("リセットされていない")
	}
}

func TestPageValidation(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService()

	if _, err := svc.Page(ctx, "nope"); !errors.Is(err, content.ErrUnknownKey) {
		t.Errorf("未知の slug: %v", err)
	}
	if err := svc.ResetPage(ctx, "nope"); !errors.Is(err, content.ErrUnknownKey) {
		t.Errorf("未知の slug(reset): %v", err)
	}

	cases := map[string]struct{ title, body string }{
		"タイトル空":    {" ", "本文"},
		"タイトル長すぎ":  {strings.Repeat("あ", 101), "本文"},
		"タイトルに改行":  {"a\nb", "本文"},
		"本文空":      {"題", "  "},
		"本文が大きすぎ":  {"題", strings.Repeat("a", content.MaxBodyBytes+1)},
		"本文に制御文字":  {"題", "a\x00b"},
		"本文にESC文字": {"題", "a\x1b[31mb"},
	}
	for name, c := range cases {
		if err := svc.SetPage(ctx, "p", c.title, c.body); !errors.Is(err, content.ErrInvalidValue) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	// 本文では改行とタブは使える
	if err := svc.SetPage(ctx, "p", "題", "a\n\tb"); err != nil {
		t.Errorf("改行とタブ: %v", err)
	}
	// ValidatePage は保存しない
	st := newMemStore()
	svc2 := content.New(st, nil, []content.PageDef{{Slug: "p", DefaultTitle: "x", DefaultBody: "y"}})
	if _, _, err := svc2.ValidatePage("p", "題", "本文"); err != nil || len(st.pages) != 0 {
		t.Errorf("ValidatePage: %v, 保存数 %d", err, len(st.pages))
	}
}
