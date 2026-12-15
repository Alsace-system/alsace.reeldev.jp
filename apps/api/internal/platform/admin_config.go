package platform

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// AdminConfig は管理画面の設定。資格情報は K8s Secret から環境変数で渡される。
type AdminConfig struct {
	// Enabled は 3 つの資格情報が揃っているときだけ true。
	Enabled      bool
	SessionKeys  string // SESSION_KEYS         id:base64(複数可)
	PasswordHash string // ADMIN_PASSWORD_HASH  argon2id のハッシュ
	TOTPSecret   string // ADMIN_TOTP_SECRET    base32

	// CookieSecure は Cookie に Secure を付けるか。既定 true。
	// ローカルの http で試すときだけ ADMIN_COOKIE_SECURE=false にする。
	CookieSecure bool
	// TrustedProxyHops は、手前にある信頼できるプロキシの段数。
	// 0 なら X-Forwarded-For を信用しない。K8s の Ingress 1 段なら 1。
	TrustedProxyHops int // TRUSTED_PROXY_HOPS 既定 0
}

// LoadAdminConfig は環境変数から管理画面の設定を読む。
//
// 資格情報が 3 つとも未設定なら管理画面は無効(Enabled=false)で、これはエラーではない。
// 一部だけ設定されている場合は設定ミスなので、起動時にエラーにする。
// エラーメッセージには変数名だけを出し、値は出さない。
func LoadAdminConfig() (AdminConfig, error) {
	cfg := AdminConfig{
		SessionKeys:  strings.TrimSpace(os.Getenv("SESSION_KEYS")),
		PasswordHash: strings.TrimSpace(os.Getenv("ADMIN_PASSWORD_HASH")),
		TOTPSecret:   strings.TrimSpace(os.Getenv("ADMIN_TOTP_SECRET")),
		CookieSecure: true,
	}

	if v := os.Getenv("ADMIN_COOKIE_SECURE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return AdminConfig{}, fmt.Errorf("ADMIN_COOKIE_SECURE: true か false を指定してください")
		}
		cfg.CookieSecure = b
	}
	if v := os.Getenv("TRUSTED_PROXY_HOPS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 5 {
			return AdminConfig{}, fmt.Errorf("TRUSTED_PROXY_HOPS: 0〜5 の整数を指定してください")
		}
		cfg.TrustedProxyHops = n
	}

	var missing []string
	for _, c := range []struct{ name, val string }{
		{"SESSION_KEYS", cfg.SessionKeys},
		{"ADMIN_PASSWORD_HASH", cfg.PasswordHash},
		{"ADMIN_TOTP_SECRET", cfg.TOTPSecret},
	} {
		if c.val == "" {
			missing = append(missing, c.name)
		}
	}
	switch len(missing) {
	case 0:
		cfg.Enabled = true
	case 3:
		// 管理画面は無効
	default:
		return AdminConfig{}, fmt.Errorf("管理画面の設定が不足しています: %s", strings.Join(missing, ", "))
	}
	return cfg, nil
}
