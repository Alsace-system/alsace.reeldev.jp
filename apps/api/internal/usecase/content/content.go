// Package content は、管理画面から編集できる文言とページを扱う。
//
// 編集できる項目は、コード側の一覧(registry.go)で固定する。
// 一覧に無いキーは保存できず、キーの打ち間違いで文言が消えることはない。
// 保存されていない項目は、一覧の既定値が使われる。
package content

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrUnknownKey   = errors.New("unknown key")
	ErrInvalidValue = errors.New("invalid value")
	ErrNotFound     = errors.New("not found")
)

const (
	defaultTextMaxRunes = 200
	maxTitleRunes       = 100
	// MaxBodyBytes はページ本文(Markdown)の上限。
	MaxBodyBytes = 20000
)

// TextDef は編集できる文言 1 つの定義。
type TextDef struct {
	Key       string
	Label     string // 管理画面に出す名前
	Default   string
	MaxRunes  int // 0 なら 200
	Multiline bool
}

// PageDef は編集できるページ 1 つの定義。本文は Markdown。
type PageDef struct {
	Slug         string
	Label        string
	DefaultTitle string
	DefaultBody  string
}

// StoredText / StoredPage は、保存されている上書き内容。
type StoredText struct {
	Key       string
	Value     string
	UpdatedAt time.Time
}

type StoredPage struct {
	Slug      string
	Title     string
	Body      string
	UpdatedAt time.Time
}

// Store は保存先の port。DeleteXxx は対象が無くてもエラーにしない。
// GetPage は無ければ ErrNotFound を返す。
type Store interface {
	ListTexts(ctx context.Context) ([]StoredText, error)
	PutText(ctx context.Context, t StoredText) error
	DeleteText(ctx context.Context, key string) error

	ListPages(ctx context.Context) ([]StoredPage, error)
	GetPage(ctx context.Context, slug string) (StoredPage, error)
	PutPage(ctx context.Context, p StoredPage) error
	DeletePage(ctx context.Context, slug string) error
}

// Text は、定義と現在の値を合わせた表示用の値。
type Text struct {
	Def        TextDef
	Value      string
	Customized bool // 既定値から変更されている
	UpdatedAt  time.Time
}

type Page struct {
	Def        PageDef
	Title      string
	Body       string
	Customized bool
	UpdatedAt  time.Time
}

type Service struct {
	store Store
	texts []TextDef
	pages []PageDef
	now   func() time.Time
}

func New(store Store, texts []TextDef, pages []PageDef) *Service {
	return &Service{store: store, texts: texts, pages: pages, now: time.Now}
}

// Message は、ErrInvalidValue に添えた利用者向けの説明だけを取り出す。
func Message(err error) string {
	if errors.Is(err, ErrInvalidValue) {
		return strings.TrimPrefix(err.Error(), ErrInvalidValue.Error()+": ")
	}
	return ""
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidValue, fmt.Sprintf(format, a...))
}

// ---- 文言 ----

func (s *Service) textDef(key string) (TextDef, bool) {
	for _, d := range s.texts {
		if d.Key == key {
			return d, true
		}
	}
	return TextDef{}, false
}

// Texts は定義の順に、現在の値を返す。
func (s *Service) Texts(ctx context.Context) ([]Text, error) {
	stored, err := s.store.ListTexts(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]StoredText, len(stored))
	for _, st := range stored {
		byKey[st.Key] = st
	}
	out := make([]Text, 0, len(s.texts))
	for _, d := range s.texts {
		t := Text{Def: d, Value: d.Default}
		if st, ok := byKey[d.Key]; ok {
			t.Value, t.Customized, t.UpdatedAt = st.Value, true, st.UpdatedAt
		}
		out = append(out, t)
	}
	return out, nil
}

// SetText は文言を保存する。既定値と同じなら、上書きを消して既定に戻す。
func (s *Service) SetText(ctx context.Context, key, value string) error {
	def, ok := s.textDef(key)
	if !ok {
		return ErrUnknownKey
	}
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
	if value == "" {
		return invalid("空にはできません。元に戻すときは「既定に戻す」を使ってください")
	}
	for _, r := range value {
		if unicode.IsControl(r) && !(def.Multiline && r == '\n') {
			return invalid("使えない制御文字(改行を含む)が入っています")
		}
	}
	max := def.MaxRunes
	if max == 0 {
		max = defaultTextMaxRunes
	}
	if n := utf8.RuneCountInString(value); n > max {
		return invalid("%d 文字以内にしてください(現在 %d 文字)", max, n)
	}

	if value == def.Default {
		return s.store.DeleteText(ctx, key)
	}
	return s.store.PutText(ctx, StoredText{Key: key, Value: value, UpdatedAt: s.now().UTC()})
}

// ResetText は文言を既定値に戻す。
func (s *Service) ResetText(ctx context.Context, key string) error {
	if _, ok := s.textDef(key); !ok {
		return ErrUnknownKey
	}
	return s.store.DeleteText(ctx, key)
}

// ---- ページ ----

func (s *Service) pageDef(slug string) (PageDef, bool) {
	for _, d := range s.pages {
		if d.Slug == slug {
			return d, true
		}
	}
	return PageDef{}, false
}

func (s *Service) Pages(ctx context.Context) ([]Page, error) {
	stored, err := s.store.ListPages(ctx)
	if err != nil {
		return nil, err
	}
	bySlug := make(map[string]StoredPage, len(stored))
	for _, sp := range stored {
		bySlug[sp.Slug] = sp
	}
	out := make([]Page, 0, len(s.pages))
	for _, d := range s.pages {
		p := Page{Def: d, Title: d.DefaultTitle, Body: d.DefaultBody}
		if sp, ok := bySlug[d.Slug]; ok {
			p.Title, p.Body, p.Customized, p.UpdatedAt = sp.Title, sp.Body, true, sp.UpdatedAt
		}
		out = append(out, p)
	}
	return out, nil
}

// Page は 1 ページを返す。定義に無い slug は ErrUnknownKey。
func (s *Service) Page(ctx context.Context, slug string) (Page, error) {
	def, ok := s.pageDef(slug)
	if !ok {
		return Page{}, ErrUnknownKey
	}
	p := Page{Def: def, Title: def.DefaultTitle, Body: def.DefaultBody}
	sp, err := s.store.GetPage(ctx, slug)
	switch {
	case err == nil:
		p.Title, p.Body, p.Customized, p.UpdatedAt = sp.Title, sp.Body, true, sp.UpdatedAt
	case errors.Is(err, ErrNotFound):
	default:
		return Page{}, err
	}
	return p, nil
}

// ValidatePage は保存せずに、タイトルと本文を検証して整えた値を返す(プレビュー用)。
func (s *Service) ValidatePage(slug, title, body string) (cleanTitle, cleanBody string, err error) {
	if _, ok := s.pageDef(slug); !ok {
		return "", "", ErrUnknownKey
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return "", "", invalid("タイトルは必須です")
	}
	for _, r := range title {
		if unicode.IsControl(r) {
			return "", "", invalid("タイトルに使えない制御文字が入っています")
		}
	}
	if n := utf8.RuneCountInString(title); n > maxTitleRunes {
		return "", "", invalid("タイトルは %d 文字以内にしてください(現在 %d 文字)", maxTitleRunes, n)
	}

	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if body == "" {
		return "", "", invalid("本文は必須です")
	}
	if len(body) > MaxBodyBytes {
		return "", "", invalid("本文は %d バイト以内にしてください(現在 %d バイト)", MaxBodyBytes, len(body))
	}
	for _, r := range body {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", "", invalid("本文に使えない制御文字が入っています")
		}
	}
	return title, body, nil
}

// SetPage はページを保存する。既定と同じ内容なら、上書きを消して既定に戻す。
func (s *Service) SetPage(ctx context.Context, slug, title, body string) error {
	title, body, err := s.ValidatePage(slug, title, body)
	if err != nil {
		return err
	}
	def, _ := s.pageDef(slug)
	if title == def.DefaultTitle && body == strings.TrimSpace(def.DefaultBody) {
		return s.store.DeletePage(ctx, slug)
	}
	return s.store.PutPage(ctx, StoredPage{Slug: slug, Title: title, Body: body, UpdatedAt: s.now().UTC()})
}

func (s *Service) ResetPage(ctx context.Context, slug string) error {
	if _, ok := s.pageDef(slug); !ok {
		return ErrUnknownKey
	}
	return s.store.DeletePage(ctx, slug)
}
