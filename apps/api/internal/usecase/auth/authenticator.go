package auth

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrRateLimited        = errors.New("too many failed attempts")
	ErrInvalidCredentials = errors.New("invalid credentials")
)

// Authenticator は管理者 1 人分のログインを判定する。
// 資格情報(パスワードのハッシュと、任意の TOTP の鍵)は K8s Secret から渡される。
// TOTP の鍵が空なら二段階認証は未導入で、パスワードのみで判定する(ADR-0010)。
type Authenticator struct {
	passwordHash string
	totpSecret   string
	limiter      *LoginLimiter
	now          func() time.Time

	mu       sync.Mutex
	lastStep int64 // 使用済みの TOTP ステップ(リプレイ防止)
}

// NewAuthenticator は資格情報の形式を検証して作る。不正なら起動時にエラーにできる。
// totpSecret は空でもよい(その場合は二段階認証なし)。空でないのに形式が不正ならエラー。
func NewAuthenticator(passwordHash, totpSecret string, limiter *LoginLimiter) (*Authenticator, error) {
	if _, err := parseHash(passwordHash); err != nil {
		return nil, errors.New("ADMIN_PASSWORD_HASH の形式が不正です")
	}
	if totpSecret != "" {
		if _, err := decodeSecret(totpSecret); err != nil {
			return nil, errors.New("ADMIN_TOTP_SECRET の形式が不正です")
		}
	}
	return &Authenticator{
		passwordHash: passwordHash,
		totpSecret:   totpSecret,
		limiter:      limiter,
		now:          time.Now,
	}, nil
}

// TOTPEnabled は二段階認証が有効か。ログイン画面にコード欄を出すかの判定に使う。
func (a *Authenticator) TOTPEnabled() bool { return a.totpSecret != "" }

// Login はパスワードを検証し、二段階認証が有効なら TOTP コードも検証する。
//
//   - どちらが間違っていても ErrInvalidCredentials を返し、区別しない
//   - パスワードが間違っていても TOTP の検証まで行う(処理時間で区別させない)
//   - 同じ TOTP コードは再利用できない
//   - 二段階認証が未導入なら code は無視する(パスワードのみで判定する)
//   - 失敗は ip ごとに数え、上限に達したら ErrRateLimited(資格情報の検証もしない)
func (a *Authenticator) Login(ip, password, code string) error {
	now := a.now()
	if !a.limiter.Allow(ip, now) {
		return ErrRateLimited
	}

	passwordOK, err := VerifyPassword(a.passwordHash, password)
	if err != nil {
		passwordOK = false
	}

	codeOK := true
	if a.TOTPEnabled() {
		// 検証と lastStep の更新を 1 つのロックで行い、同じコードの同時使用を防ぐ。
		a.mu.Lock()
		step, ok := VerifyTOTP(a.totpSecret, code, now, a.lastStep)
		codeOK = ok
		if passwordOK && codeOK {
			a.lastStep = step
		}
		a.mu.Unlock()
	}

	if !passwordOK || !codeOK {
		a.limiter.Fail(ip, now)
		return ErrInvalidCredentials
	}
	a.limiter.Reset(ip)
	return nil
}
