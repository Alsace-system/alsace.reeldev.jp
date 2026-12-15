package main

import (
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	httpadapter "alsace.reeldev.jp/apps/api/internal/adapter/http"
	"alsace.reeldev.jp/apps/api/internal/adapter/http/admin"
	"alsace.reeldev.jp/apps/api/internal/adapter/markdown"
	"alsace.reeldev.jp/apps/api/internal/adapter/sqlite"
	"alsace.reeldev.jp/apps/api/internal/platform"
	"alsace.reeldev.jp/apps/api/internal/usecase/audit"
	"alsace.reeldev.jp/apps/api/internal/usecase/auth"
	"alsace.reeldev.jp/apps/api/internal/usecase/content"
)

// buildAdmin は管理画面を組み立てる。資格情報が未設定なら何もマウントしない(/admin は 404)。
// 設定が一部だけ、または形式が不正なときはエラーにして、起動を止める。
func buildAdmin(db *sql.DB, log *slog.Logger) ([]httpadapter.Mount, error) {
	cfg, err := platform.LoadAdminConfig()
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		log.Warn("管理画面は無効です(SESSION_KEYS / ADMIN_PASSWORD_HASH / ADMIN_TOTP_SECRET が未設定)")
		return nil, nil
	}

	keys, err := auth.ParseSigningKeys(cfg.SessionKeys)
	if err != nil {
		return nil, fmt.Errorf("SESSION_KEYS: %w", err)
	}
	// ログイン失敗は IP ごとに 15 分で 5 回まで。
	authn, err := auth.NewAuthenticator(cfg.PasswordHash, cfg.TOTPSecret, auth.NewLoginLimiter(5, 15*time.Minute))
	if err != nil {
		return nil, err
	}

	h, err := admin.New(admin.Deps{
		Auth:     authn,
		Sessions: auth.NewSessions(keys),
		Audit:    audit.New(sqlite.NewAuditStore(db)),
		Content:  content.New(sqlite.NewContentStore(db), content.DefaultTexts(), content.DefaultPages()),
		Render:   markdown.Render,
		Log:      log,
	}, admin.Config{
		CookieSecure:     cfg.CookieSecure,
		TrustedProxyHops: cfg.TrustedProxyHops,
	})
	if err != nil {
		return nil, err
	}

	if !cfg.CookieSecure {
		log.Warn("ADMIN_COOKIE_SECURE=false です。本番では true にしてください")
	}
	log.Info("管理画面を有効にしました", "path", "/admin/", "trusted_proxy_hops", cfg.TrustedProxyHops)

	return []httpadapter.Mount{
		{Pattern: "/admin/", Handler: h},
		{Pattern: "/admin", Handler: http.RedirectHandler("/admin/", http.StatusPermanentRedirect)},
	}, nil
}
