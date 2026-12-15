package platform

import "testing"

// setAdminEnv は管理画面まわりの環境変数を一括で設定する。空文字は未設定と同じ扱い。
func setAdminEnv(t *testing.T, sessionKeys, passwordHash, totpSecret string) {
	t.Helper()
	t.Setenv("SESSION_KEYS", sessionKeys)
	t.Setenv("ADMIN_PASSWORD_HASH", passwordHash)
	t.Setenv("ADMIN_TOTP_SECRET", totpSecret)
	t.Setenv("ADMIN_COOKIE_SECURE", "")
	t.Setenv("TRUSTED_PROXY_HOPS", "")
}

func TestLoadAdminConfigTOTPIsOptional(t *testing.T) {
	cases := []struct {
		name        string
		keys, hash  string
		totp        string
		wantEnabled bool
		wantTOTP    bool
		wantErr     bool
	}{
		{"何も無ければ無効", "", "", "", false, false, false},
		{"パスワードのみで有効(初期設定)", "k1:xxx", "hash", "", true, false, false},
		{"TOTP ありで有効(二段階認証)", "k1:xxx", "hash", "SECRET", true, true, false},
		{"SESSION_KEYS だけは設定ミス", "k1:xxx", "", "", false, false, true},
		{"パスワードだけは設定ミス", "", "hash", "", false, false, true},
		{"TOTP だけは設定ミス", "", "", "SECRET", false, false, true},
		{"TOTP と片方だけも設定ミス", "k1:xxx", "", "SECRET", false, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setAdminEnv(t, c.keys, c.hash, c.totp)
			cfg, err := LoadAdminConfig()
			if c.wantErr {
				if err == nil {
					t.Fatalf("エラーになるべき: %+v", cfg)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Enabled != c.wantEnabled || cfg.TOTPEnabled() != c.wantTOTP {
				t.Fatalf("Enabled=%v TOTP=%v, want %v/%v", cfg.Enabled, cfg.TOTPEnabled(), c.wantEnabled, c.wantTOTP)
			}
		})
	}
}
