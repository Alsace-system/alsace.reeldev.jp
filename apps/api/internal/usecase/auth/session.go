package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	// AbsoluteTTL はログインからの最大寿命。操作しても延びない。
	AbsoluteTTL = 8 * time.Hour
	// IdleTTL は最後の操作からの無操作許容時間。
	IdleTTL = 30 * time.Minute
	// RefreshAfter は LastSeen を更新して Cookie を再発行する最小間隔の目安。
	RefreshAfter = time.Minute

	maxTokenLen  = 1024
	maxClockSkew = time.Minute
	minKeyBytes  = 32
)

var (
	ErrInvalidToken = errors.New("invalid session token")
	ErrExpired      = errors.New("session expired")
)

var keyIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// SigningKeys は署名鍵の集合。先頭が署名用、全部が検証用(無停止の鍵交換のため)。
type SigningKeys struct {
	activeID string
	keys     map[string][]byte
}

// ParseSigningKeys は "id1:base64,id2:base64" を読む。エラーに鍵の中身は含めない。
func ParseSigningKeys(s string) (*SigningKeys, error) {
	ks := &SigningKeys{keys: map[string][]byte{}}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, enc, ok := strings.Cut(part, ":")
		if !ok || !keyIDRe.MatchString(id) {
			return nil, errors.New("鍵は id:base64 の形式で指定してください")
		}
		raw, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return nil, fmt.Errorf("鍵 %q: base64 として読めません", id)
		}
		if len(raw) < minKeyBytes {
			return nil, fmt.Errorf("鍵 %q: %d バイト以上が必要です", id, minKeyBytes)
		}
		if _, dup := ks.keys[id]; dup {
			return nil, fmt.Errorf("鍵 ID %q が重複しています", id)
		}
		ks.keys[id] = raw
		if ks.activeID == "" {
			ks.activeID = id
		}
	}
	if ks.activeID == "" {
		return nil, errors.New("鍵が 1 つも指定されていません")
	}
	return ks, nil
}

func (k *SigningKeys) sign(id, payload string) []byte {
	mac := hmac.New(sha256.New, k.keys[id])
	mac.Write([]byte("alsace-session-v1."))
	mac.Write([]byte(id + "." + payload))
	return mac.Sum(nil)
}

// Session は検証済みのセッション内容。
type Session struct {
	IssuedAt time.Time
	LastSeen time.Time
	CSRF     string
}

// CheckCSRF はフォームなどで受け取ったトークンがセッションのものと一致するか。
func (s Session) CheckCSRF(got string) bool {
	if s.CSRF == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(s.CSRF), []byte(got)) == 1
}

type payload struct {
	IAT  int64  `json:"iat"`
	Seen int64  `json:"seen"`
	CSRF string `json:"csrf"`
}

// Sessions は署名付きセッショントークンを発行・検証する。DB は使わない。
// 個別の失効はできないが、署名鍵を入れ替えれば全セッションを無効化できる。
//
// トークン形式: <鍵ID>.<payload(base64url JSON)>.<署名(base64url)>
type Sessions struct{ keys *SigningKeys }

func NewSessions(keys *SigningKeys) *Sessions { return &Sessions{keys: keys} }

var tokenEnc = base64.RawURLEncoding

// Issue はログイン成功時に新しいセッションを発行する。CSRF トークンもここで作る。
func (m *Sessions) Issue(now time.Time) (string, Session, error) {
	csrf := make([]byte, 24)
	if _, err := rand.Read(csrf); err != nil {
		return "", Session{}, err
	}
	s := Session{
		IssuedAt: time.Unix(now.Unix(), 0),
		LastSeen: time.Unix(now.Unix(), 0),
		CSRF:     tokenEnc.EncodeToString(csrf),
	}
	tok, err := m.encode(s)
	return tok, s, err
}

// Refresh は同じセッション(発行時刻・CSRF 据え置き)で LastSeen だけを更新したトークンを返す。
func (m *Sessions) Refresh(s Session, now time.Time) (string, Session, error) {
	s.LastSeen = time.Unix(now.Unix(), 0)
	tok, err := m.encode(s)
	return tok, s, err
}

func (m *Sessions) encode(s Session) (string, error) {
	raw, err := json.Marshal(payload{IAT: s.IssuedAt.Unix(), Seen: s.LastSeen.Unix(), CSRF: s.CSRF})
	if err != nil {
		return "", err
	}
	p := tokenEnc.EncodeToString(raw)
	id := m.keys.activeID
	return id + "." + p + "." + tokenEnc.EncodeToString(m.keys.sign(id, p)), nil
}

// Parse はトークンを検証してセッションを返す。
// 署名の不一致・形式不正・未知の鍵は ErrInvalidToken、期限切れは ErrExpired。
func (m *Sessions) Parse(token string, now time.Time) (Session, error) {
	if token == "" || len(token) > maxTokenLen {
		return Session{}, ErrInvalidToken
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Session{}, ErrInvalidToken
	}
	id, p, sig := parts[0], parts[1], parts[2]
	if _, ok := m.keys.keys[id]; !ok {
		return Session{}, ErrInvalidToken
	}
	gotSig, err := tokenEnc.DecodeString(sig)
	if err != nil || !hmac.Equal(gotSig, m.keys.sign(id, p)) {
		return Session{}, ErrInvalidToken
	}
	raw, err := tokenEnc.DecodeString(p)
	if err != nil {
		return Session{}, ErrInvalidToken
	}
	var pl payload
	if err := json.Unmarshal(raw, &pl); err != nil || pl.CSRF == "" {
		return Session{}, ErrInvalidToken
	}

	s := Session{IssuedAt: time.Unix(pl.IAT, 0), LastSeen: time.Unix(pl.Seen, 0), CSRF: pl.CSRF}
	if s.IssuedAt.After(now.Add(maxClockSkew)) || s.LastSeen.After(now.Add(maxClockSkew)) {
		return Session{}, ErrInvalidToken
	}
	if now.Sub(s.IssuedAt) > AbsoluteTTL || now.Sub(s.LastSeen) > IdleTTL {
		return Session{}, ErrExpired
	}
	return s, nil
}
