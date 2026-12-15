// Package audit は管理操作の監査ログを記録する。
//
// 記録するのは「誰が・いつ・何を」だけ。パスワード、トークン、本文などの値は
// 渡さないこと(Target には ID や名前など、値ではない識別子だけを入れる)。
package audit

import (
	"context"
	"errors"
	"time"
)

const (
	maxFieldLen = 200
	// MaxRecent は Recent が返す件数の上限。
	MaxRecent = 100
)

var ErrInvalidEntry = errors.New("invalid audit entry")

// Entry は 1 件の記録。
type Entry struct {
	At        time.Time
	Actor     string // 例: "admin"、ログイン前は "anonymous"
	Action    string // 例: "login.success"、"login.failure"、"announcement.publish"
	Target    string // 例: "announcement:42"
	RemoteIP  string
	RequestID string
}

// Store は保存先の port。
type Store interface {
	Append(ctx context.Context, e Entry) error
	// Recent は新しい順に最大 limit 件を返す。
	Recent(ctx context.Context, limit int) ([]Entry, error)
}

type Service struct {
	store Store
	now   func() time.Time
}

func New(store Store) *Service {
	return &Service{store: store, now: time.Now}
}

// Record は記録を追加する。時刻はここで UTC で付ける。
// 長すぎる項目は切り詰める(ログ汚染と肥大の防止)。
func (s *Service) Record(ctx context.Context, e Entry) error {
	if e.Actor == "" || e.Action == "" {
		return ErrInvalidEntry
	}
	e.At = s.now().UTC()
	e.Actor = clip(e.Actor)
	e.Action = clip(e.Action)
	e.Target = clip(e.Target)
	e.RemoteIP = clip(e.RemoteIP)
	e.RequestID = clip(e.RequestID)
	return s.store.Append(ctx, e)
}

// Recent は直近の記録を返す。limit は 1〜MaxRecent に丸める。
func (s *Service) Recent(ctx context.Context, limit int) ([]Entry, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > MaxRecent {
		limit = MaxRecent
	}
	return s.store.Recent(ctx, limit)
}

func clip(s string) string {
	if len(s) <= maxFieldLen {
		return s
	}
	// UTF-8 の途中で切らない
	cut := maxFieldLen
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}
