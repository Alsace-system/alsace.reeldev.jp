// Package project は、公式サイトの「Projects」に載せるプロジェクトを扱う。
// 管理画面から追加・編集・削除でき、「公開」にしたものだけが公開サイトに出る。
package project

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrNotFound = errors.New("project not found")
	ErrExists   = errors.New("project already exists")
	ErrInvalid  = errors.New("invalid project")
	ErrLimit    = errors.New("project limit reached")
)

// Status はプロジェクトの状態。
type Status string

const (
	StatusActive   Status = "ACTIVE"
	StatusWIP      Status = "WIP"
	StatusDone     Status = "DONE"
	StatusArchived Status = "ARCHIVED"
)

// Statuses は、選べる状態の一覧(表示順)。
func Statuses() []Status {
	return []Status{StatusActive, StatusWIP, StatusDone, StatusArchived}
}

const (
	MaxProjects  = 100
	MaxBodyBytes = 20000
	MaxOrder     = 9999
	DefaultOrder = 100

	maxTitleRunes   = 100
	maxSummaryRunes = 300
	maxStackRunes   = 100
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// 管理画面の URL(/admin/projects/new)と衝突するスラッグ。
var reservedSlugs = map[string]bool{"new": true}

// Project は 1 件のプロジェクト。
type Project struct {
	Slug      string
	Title     string
	Summary   string
	Status    Status
	Stack     string // 使用技術。無ければ空
	Body      string // 詳細(Markdown)。無ければ空
	Order     int    // 小さいほど先に表示
	Published bool
	UpdatedAt time.Time
}

// Input は、画面から受け取る入力(検証前)。
type Input struct {
	Slug, Title, Summary, Status, Stack, Body string
	Order                                     int
	Published                                 bool
}

// Store は保存先の port。
// Create は同じスラッグがあれば ErrExists、Update / Delete / Get は無ければ ErrNotFound を返すこと。
type Store interface {
	List(ctx context.Context) ([]Project, error)
	Get(ctx context.Context, slug string) (Project, error)
	Create(ctx context.Context, p Project) error
	Update(ctx context.Context, p Project) error
	Delete(ctx context.Context, slug string) error
}

type Service struct {
	store Store
	now   func() time.Time
}

func New(store Store) *Service { return &Service{store: store, now: time.Now} }

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Message は、エラーに対応する、利用者向けの説明を返す。対応するものが無ければ空。
func Message(err error) string {
	switch {
	case errors.Is(err, ErrInvalid):
		return strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
	case errors.Is(err, ErrExists):
		return "このスラッグは、すでに使われています"
	case errors.Is(err, ErrLimit):
		return fmt.Sprintf("プロジェクトは %d 件までです", MaxProjects)
	}
	return ""
}

func oneLine(label, v string, maxRunes int, required bool) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			return "", invalidf("%sは必須です", label)
		}
		return "", nil
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return "", invalidf("%sに使えない文字(改行など)が入っています", label)
		}
	}
	if n := utf8.RuneCountInString(v); n > maxRunes {
		return "", invalidf("%sは %d 文字以内にしてください(現在 %d 文字)", label, maxRunes, n)
	}
	return v, nil
}

// Validate は入力を検証して、整えた Project を返す(保存はしない。プレビューにも使う)。
func (s *Service) Validate(in Input) (Project, error) {
	slug := strings.TrimSpace(in.Slug)
	if !slugRe.MatchString(slug) {
		return Project{}, invalidf("スラッグは、英小文字・数字・ハイフンで、63 文字以内にしてください")
	}
	if reservedSlugs[slug] {
		return Project{}, invalidf("スラッグ「%s」は使えません", slug)
	}

	title, err := oneLine("タイトル", in.Title, maxTitleRunes, true)
	if err != nil {
		return Project{}, err
	}
	summary, err := oneLine("概要", in.Summary, maxSummaryRunes, true)
	if err != nil {
		return Project{}, err
	}
	stack, err := oneLine("使用技術", in.Stack, maxStackRunes, false)
	if err != nil {
		return Project{}, err
	}

	status := Status(in.Status)
	valid := false
	for _, st := range Statuses() {
		if st == status {
			valid = true
		}
	}
	if !valid {
		return Project{}, invalidf("状態の値が正しくありません")
	}

	if in.Order < 0 || in.Order > MaxOrder {
		return Project{}, invalidf("表示順は 0〜%d の整数で指定してください", MaxOrder)
	}

	body := strings.TrimSpace(strings.ReplaceAll(in.Body, "\r\n", "\n"))
	if len(body) > MaxBodyBytes {
		return Project{}, invalidf("詳細は %d バイト以内にしてください(現在 %d バイト)", MaxBodyBytes, len(body))
	}
	for _, r := range body {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return Project{}, invalidf("詳細に使えない制御文字が入っています")
		}
	}

	return Project{
		Slug: slug, Title: title, Summary: summary, Status: status, Stack: stack,
		Body: body, Order: in.Order, Published: in.Published,
	}, nil
}

// Create は新しいプロジェクトを作る。
func (s *Service) Create(ctx context.Context, in Input) (Project, error) {
	p, err := s.Validate(in)
	if err != nil {
		return Project{}, err
	}
	all, err := s.store.List(ctx)
	if err != nil {
		return Project{}, err
	}
	if len(all) >= MaxProjects {
		return Project{}, ErrLimit
	}
	p.UpdatedAt = s.now().UTC()
	if err := s.store.Create(ctx, p); err != nil {
		return Project{}, err
	}
	return p, nil
}

// Update は既存のプロジェクトを更新する(スラッグは変えられない)。
func (s *Service) Update(ctx context.Context, in Input) (Project, error) {
	p, err := s.Validate(in)
	if err != nil {
		return Project{}, err
	}
	p.UpdatedAt = s.now().UTC()
	if err := s.store.Update(ctx, p); err != nil {
		return Project{}, err
	}
	return p, nil
}

func (s *Service) Delete(ctx context.Context, slug string) error {
	if !slugRe.MatchString(slug) {
		return ErrNotFound
	}
	return s.store.Delete(ctx, slug)
}

func (s *Service) Get(ctx context.Context, slug string) (Project, error) {
	if !slugRe.MatchString(slug) {
		return Project{}, ErrNotFound
	}
	return s.store.Get(ctx, slug)
}

// List は、公開・非公開を問わず、表示順に返す(管理画面用)。
func (s *Service) List(ctx context.Context) ([]Project, error) {
	all, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Order != all[j].Order {
			return all[i].Order < all[j].Order
		}
		return all[i].Slug < all[j].Slug
	})
	return all, nil
}

// ListPublished は、公開中のものだけを表示順に返す(公開サイト用)。
func (s *Service) ListPublished(ctx context.Context) ([]Project, error) {
	all, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(all))
	for _, p := range all {
		if p.Published {
			out = append(out, p)
		}
	}
	return out, nil
}

// GetPublished は、公開中のものだけを返す。非公開は ErrNotFound(存在を知らせない)。
func (s *Service) GetPublished(ctx context.Context, slug string) (Project, error) {
	p, err := s.Get(ctx, slug)
	if err != nil {
		return Project{}, err
	}
	if !p.Published {
		return Project{}, ErrNotFound
	}
	return p, nil
}
