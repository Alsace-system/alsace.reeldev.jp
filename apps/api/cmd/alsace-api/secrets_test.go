package main

import (
	"bytes"
	"strings"
	"testing"
)

func runSecretsForTest(t *testing.T, args ...string) (stdout, stderr string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	if err := runSecrets(args, &out, &errBuf); err != nil {
		t.Fatalf("runSecrets %v: %v (stderr: %s)", args, err, errBuf.String())
	}
	return out.String(), errBuf.String()
}

// 初期設定では TOTP を生成しないこと。パスワードだけで始められるのが要点。
func TestSecretsInitWithoutTOTPByDefault(t *testing.T) {
	for _, format := range []string{"yaml", "bash", "powershell", "env"} {
		t.Run(format, func(t *testing.T) {
			stdout, stderr := runSecretsForTest(t, "init", "-format", format)
			if !strings.Contains(stdout, "SESSION_KEYS") || !strings.Contains(stdout, "ADMIN_PASSWORD_HASH") {
				t.Fatalf("必須の資格情報が無い:\n%s", stdout)
			}
			if strings.Contains(stdout, "ADMIN_TOTP_SECRET") {
				t.Fatalf("既定で TOTP が含まれている:\n%s", stdout)
			}
			if !strings.Contains(stderr, "管理者パスワード") {
				t.Fatalf("初期パスワードが表示されていない:\n%s", stderr)
			}
			if strings.Contains(stderr, "TOTP 共有鍵") || strings.Contains(stderr, "otpauth://") {
				t.Fatalf("既定で TOTP 登録情報が表示されている:\n%s", stderr)
			}
			if !strings.Contains(stderr, "secrets totp") {
				t.Fatalf("後付け手順の案内が無い:\n%s", stderr)
			}
		})
	}
}

func TestSecretsInitWithTOTP(t *testing.T) {
	stdout, stderr := runSecretsForTest(t, "init", "-format", "bash", "-with-totp")
	if !strings.Contains(stdout, "export ADMIN_TOTP_SECRET='") {
		t.Fatalf("ADMIN_TOTP_SECRET が無い:\n%s", stdout)
	}
	if !strings.Contains(stderr, "TOTP 共有鍵") || !strings.Contains(stderr, "otpauth://totp/") {
		t.Fatalf("登録情報が表示されていない:\n%s", stderr)
	}
}

// 後付け用コマンドは ADMIN_TOTP_SECRET だけを発行し、登録と再起動の順序を案内すること。
func TestSecretsTOTP(t *testing.T) {
	for _, tc := range []struct{ format, want string }{
		{"env", "ADMIN_TOTP_SECRET="},
		{"bash", "export ADMIN_TOTP_SECRET='"},
		{"powershell", "$env:ADMIN_TOTP_SECRET = '"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			stdout, stderr := runSecretsForTest(t, "totp", "-format", tc.format)
			if !strings.HasPrefix(stdout, tc.want) {
				t.Fatalf("stdout = %q, want prefix %q", stdout, tc.want)
			}
			if strings.Contains(stdout, "SESSION_KEYS") || strings.Contains(stdout, "ADMIN_PASSWORD_HASH") {
				t.Fatalf("TOTP 以外まで発行している:\n%s", stdout)
			}
			if !strings.Contains(stderr, "otpauth://totp/") || !strings.Contains(stderr, "再起動") {
				t.Fatalf("登録・再起動の案内が無い:\n%s", stderr)
			}
		})
	}

	var out, errBuf bytes.Buffer
	if err := runSecrets([]string{"totp", "-format", "yaml"}, &out, &errBuf); err == nil {
		t.Fatal("totp の -format yaml はエラーになるべき")
	}
}
