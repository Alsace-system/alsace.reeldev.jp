// Package auth は管理者 1 人のログインとセッションを扱う。
//
// 構成:
//   - password.go      argon2id によるパスワードのハッシュと検証
//   - totp.go          RFC 6238 の TOTP(標準ライブラリのみ)
//   - session.go       署名付きセッショントークン(期限・CSRF・鍵の複数持ち)
//   - limiter.go       IP ごとのログイン失敗の制限
//   - authenticator.go 上記を束ねたログイン判定
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// MaxPasswordBytes はこれを超える入力を argon2 に渡さない(CPU・メモリの浪費を防ぐ)。
const MaxPasswordBytes = 256

var ErrInvalidHash = errors.New("invalid password hash")

// Params は argon2id の設定。
type Params struct {
	Memory  uint32 // KiB
	Time    uint32
	Threads uint8
	KeyLen  uint32
}

// DefaultParams は OWASP の推奨(64MiB / 3 回 / 2 並列)に沿った値。
var DefaultParams = Params{Memory: 64 * 1024, Time: 3, Threads: 2, KeyLen: 32}

const saltLen = 16

var b64 = base64.RawStdEncoding

func validParams(p Params) bool {
	return p.Threads >= 1 && p.Threads <= 16 &&
		p.Time >= 1 && p.Time <= 10 &&
		p.Memory >= 8*uint32(p.Threads) && p.Memory <= 1<<20 &&
		p.KeyLen >= 16 && p.KeyLen <= 64
}

// HashPassword は DefaultParams でハッシュ化する。
// 形式: $argon2id$v=19$m=65536,t=3,p=2$<salt>$<hash>
func HashPassword(password string) (string, error) {
	return HashPasswordWith(password, DefaultParams)
}

func HashPasswordWith(password string, p Params) (string, error) {
	if !validParams(p) {
		return "", errors.New("argon2 のパラメータが範囲外です")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.Memory, p.Time, p.Threads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

type parsedHash struct {
	params Params
	salt   []byte
	hash   []byte
}

// parseHash は形式と範囲を検証する。巨大なメモリ指定などでの DoS を避けるため、
// 範囲外の値は受け付けない。
func parseHash(encoded string) (parsedHash, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return parsedHash{}, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return parsedHash{}, ErrInvalidHash
	}
	var p Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return parsedHash{}, ErrInvalidHash
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return parsedHash{}, ErrInvalidHash
	}
	hash, err := b64.DecodeString(parts[5])
	if err != nil {
		return parsedHash{}, ErrInvalidHash
	}
	p.KeyLen = uint32(len(hash))
	if !validParams(p) {
		return parsedHash{}, ErrInvalidHash
	}
	return parsedHash{params: p, salt: salt, hash: hash}, nil
}

// VerifyPassword は一致すれば true。ハッシュ自体が不正な場合は ErrInvalidHash。
// 比較は定数時間で行う。
func VerifyPassword(encoded, password string) (bool, error) {
	h, err := parseHash(encoded)
	if err != nil {
		return false, err
	}
	if len(password) > MaxPasswordBytes {
		return false, nil
	}
	got := argon2.IDKey([]byte(password), h.salt, h.params.Time, h.params.Memory, h.params.Threads, h.params.KeyLen)
	return subtle.ConstantTimeCompare(got, h.hash) == 1, nil
}
