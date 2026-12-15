package main

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"alsace.reeldev.jp/apps/api/internal/usecase/auth"
)

const secretsUsage = `使い方:
  alsace-api secrets init [-name alsace-secrets] [-namespace alsace] [-format yaml|powershell|bash|env]
      K8s の Secret マニフェストを標準出力に出す(kubectl create -f - に渡す)。
      -format powershell / bash / env はローカルで管理画面を試す用で、環境変数の形で出す
      管理者の初期パスワードと TOTP の登録情報は標準エラーに 1 度だけ表示する
  alsace-api secrets new-key
      鍵 1 本分(id:base64)を標準出力に出す。SESSION_KEYS の鍵交換用
`

const totpIssuer = "Alsace-system"

var k8sNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

func runSecrets(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, secretsUsage)
		return errors.New("secrets のサブコマンドを指定してください")
	}
	switch args[0] {
	case "init":
		return secretsInit(args[1:], stdout, stderr)
	case "new-key":
		return secretsNewKey(stdout, stderr)
	default:
		fmt.Fprint(stderr, secretsUsage)
		return fmt.Errorf("不明なサブコマンド %q", args[0])
	}
}

// newKeyEntry は "id:base64" 形式の鍵を 1 本作る。
// ID は作成日 + 乱数で、同じ日に複数作っても衝突しない。
func newKeyEntry(now time.Time) (string, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	id := "k" + now.UTC().Format("20060102") + "-" + hex.EncodeToString(suffix)
	return id + ":" + base64.StdEncoding.EncodeToString(key), nil
}

// newPassword は 120 ビットの乱数から、読み間違えにくい形(XXXX-XXXX-...)のパスワードを作る。
func newPassword() (string, error) {
	b := make([]byte, 15)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s := base32.StdEncoding.EncodeToString(b) // 24 文字(A-Z, 2-7)
	groups := make([]string, 0, 6)
	for i := 0; i < len(s); i += 4 {
		groups = append(groups, s[i:i+4])
	}
	return strings.Join(groups, "-"), nil
}

func secretsInit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("secrets init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "alsace-secrets", "Secret 名")
	namespace := fs.String("namespace", "alsace", "namespace")
	format := fs.String("format", "yaml", "出力形式: yaml(K8s Secret)| powershell | env(ローカル確認用)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !k8sNameRe.MatchString(*name) || !k8sNameRe.MatchString(*namespace) {
		return errors.New("-name / -namespace は小文字英数字と - . のみ使えます")
	}

	sessionKeys, err := newKeyEntry(time.Now())
	if err != nil {
		return err
	}
	password, err := newPassword()
	if err != nil {
		return err
	}
	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	totpSecret, err := auth.NewTOTPSecret()
	if err != nil {
		return err
	}

	switch *format {
	case "yaml":
		// 下で Secret マニフェストを出す
	case "powershell", "bash", "env":
		// ローカル確認用。http で試すので Cookie の Secure は外す
		for _, kv := range [][2]string{
			{"SESSION_KEYS", sessionKeys},
			{"ADMIN_PASSWORD_HASH", passwordHash},
			{"ADMIN_TOTP_SECRET", totpSecret},
			{"ADMIN_COOKIE_SECURE", "false"},
		} {
			if *format == "powershell" {
				fmt.Fprintf(stdout, "$env:%s = '%s'\n", kv[0], kv[1]) // 単一引用符: ハッシュの $ を展開させない
			} else if *format == "bash" {
				// 単一引用符で囲む。eval してもハッシュの $ が変数として展開されない
				fmt.Fprintf(stdout, "export %s='%s'\n", kv[0], kv[1])
			} else {
				fmt.Fprintf(stdout, "%s=%s\n", kv[0], kv[1])
			}
		}
		fmt.Fprintln(stderr, "ローカル確認用の資格情報を生成しました(本番の Secret には使わないでください)。")
		fmt.Fprintln(stderr)
		fmt.Fprintf(stderr, "  管理者パスワード : %s\n", password)
		fmt.Fprintf(stderr, "  TOTP 共有鍵      : %s\n", totpSecret)
		fmt.Fprintf(stderr, "  登録用 URI       : %s\n", auth.ProvisioningURI(totpIssuer, "admin", totpSecret))
		return nil
	default:
		return errors.New("-format は yaml | powershell | bash | env のいずれかです")
	}

	// 標準出力には Secret マニフェストだけを出す。パスワードの平文は含めない。
	fmt.Fprintf(stdout, `apiVersion: v1
kind: Secret
metadata:
  name: %s
  namespace: %s
type: Opaque
stringData:
  # Cookie の署名鍵。先頭で署名し、全部で検証する
  SESSION_KEYS: %q
  # 管理者パスワードの argon2id ハッシュ(平文は保存しない)
  ADMIN_PASSWORD_HASH: %q
  # TOTP の共有鍵
  ADMIN_TOTP_SECRET: %q
`, *name, *namespace, sessionKeys, passwordHash, totpSecret)

	// 平文のパスワードと登録情報は、標準エラーに 1 度だけ。ファイルには残さない。
	fmt.Fprintln(stderr, "Secret を生成しました。次の情報は、この画面に 1 度しか表示されません。")
	fmt.Fprintln(stderr)
	fmt.Fprintf(stderr, "  管理者パスワード : %s\n", password)
	fmt.Fprintf(stderr, "  TOTP 共有鍵      : %s\n", totpSecret)
	fmt.Fprintf(stderr, "  登録用 URI       : %s\n", auth.ProvisioningURI(totpIssuer, "admin", totpSecret))
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "- パスワードはパスワードマネージャーに、TOTP は認証アプリに登録してください")
	fmt.Fprintln(stderr, "- この出力はファイルに残さず、kubectl create -f - に直接渡してください")
	fmt.Fprintln(stderr, "- 既存の Secret があると create は失敗します。鍵やパスワードを誤って上書きしないためで、apply は使わないでください")
	fmt.Fprintln(stderr, "- パスワードや TOTP を作り直すときは、Secret を削除して再実行します(全セッションも無効になります)")
	return nil
}

func secretsNewKey(stdout, stderr io.Writer) error {
	entry, err := newKeyEntry(time.Now())
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, entry)
	fmt.Fprintln(stderr, "SESSION_KEYS の先頭に追加し、古い鍵は残してください(旧セッションを消さないため)。")
	fmt.Fprintln(stderr, "旧セッションの期限が切れたら、古い鍵を外せます。")
	return nil
}
