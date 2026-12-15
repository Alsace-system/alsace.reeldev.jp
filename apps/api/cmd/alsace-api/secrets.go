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
  alsace-api secrets init [-name alsace-secrets] [-namespace alsace] [-format yaml|powershell|bash|env] [-with-totp]
      K8s の Secret マニフェストを標準出力に出す(kubectl create -f - に渡す)。
      -format powershell / bash / env はローカルで管理画面を試す用で、環境変数の形で出す
      初期設定ではパスワードのみでログインできる。二段階認証(認証アプリ)は
      設定が済んでから secrets totp で後付けする。最初から入れたい場合だけ -with-totp を付ける
      管理者の初期パスワード(と -with-totp 時は TOTP の登録情報)は標準エラーに 1 度だけ表示する
  alsace-api secrets totp [-format env|powershell|bash]
      二段階認証を後付けするための TOTP 共有鍵(ADMIN_TOTP_SECRET)を 1 つ発行する。
      認証アプリに登録してから、環境変数(Secret)に追加して再起動すると有効になる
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
	case "totp":
		return secretsTOTP(args[1:], stdout, stderr)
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

// printEnvVars は環境変数を format の形で stdout に出す。
// 単一引用符で囲み、パスワードハッシュ中の $ がシェルで展開されないようにする。
func printEnvVars(stdout io.Writer, format string, kvs [][2]string) {
	for _, kv := range kvs {
		switch format {
		case "powershell":
			fmt.Fprintf(stdout, "$env:%s = '%s'\n", kv[0], kv[1])
		case "bash":
			fmt.Fprintf(stdout, "export %s='%s'\n", kv[0], kv[1])
		default: // env
			fmt.Fprintf(stdout, "%s=%s\n", kv[0], kv[1])
		}
	}
}

// printTOTPRegistration は認証アプリへの登録情報を stderr に 1 度だけ出す。
func printTOTPRegistration(stderr io.Writer, totpSecret string) {
	fmt.Fprintf(stderr, "  TOTP 共有鍵      : %s\n", totpSecret)
	fmt.Fprintf(stderr, "  登録用 URI       : %s\n", auth.ProvisioningURI(totpIssuer, "admin", totpSecret))
}

func secretsInit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("secrets init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "alsace-secrets", "Secret 名")
	namespace := fs.String("namespace", "alsace", "namespace")
	format := fs.String("format", "yaml", "出力形式: yaml(K8s Secret)| powershell | bash | env(ローカル確認用)")
	withTOTP := fs.Bool("with-totp", false, "最初から二段階認証(TOTP)も入れる。既定はパスワードのみで、後から secrets totp で追加する")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !k8sNameRe.MatchString(*name) || !k8sNameRe.MatchString(*namespace) {
		return errors.New("-name / -namespace は小文字英数字と - . のみ使えます")
	}
	switch *format {
	case "yaml", "powershell", "bash", "env":
	default:
		return errors.New("-format は yaml | powershell | bash | env のいずれかです")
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
	// TOTP は既定では作らない。初期設定の段階で認証アプリの登録まで強いないため(ADR-0010)。
	var totpSecret string
	if *withTOTP {
		totpSecret, err = auth.NewTOTPSecret()
		if err != nil {
			return err
		}
	}

	if *format != "yaml" {
		// ローカル確認用。http で試すので Cookie の Secure は外す
		kvs := [][2]string{
			{"SESSION_KEYS", sessionKeys},
			{"ADMIN_PASSWORD_HASH", passwordHash},
		}
		if *withTOTP {
			kvs = append(kvs, [2]string{"ADMIN_TOTP_SECRET", totpSecret})
		}
		kvs = append(kvs, [2]string{"ADMIN_COOKIE_SECURE", "false"})
		printEnvVars(stdout, *format, kvs)

		fmt.Fprintln(stderr, "ローカル確認用の資格情報を生成しました(本番の Secret には使わないでください)。")
		fmt.Fprintln(stderr)
		fmt.Fprintf(stderr, "  管理者パスワード : %s\n", password)
		if *withTOTP {
			printTOTPRegistration(stderr, totpSecret)
		} else {
			fmt.Fprintln(stderr)
			fmt.Fprintln(stderr, "二段階認証は未導入です。まずはパスワードだけでログインできます。")
			fmt.Fprintln(stderr, "設定が済んだら alsace-api secrets totp で共有鍵を発行し、ADMIN_TOTP_SECRET を追加して再起動してください。")
		}
		return nil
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
`, *name, *namespace, sessionKeys, passwordHash)
	if *withTOTP {
		fmt.Fprintf(stdout, `  # TOTP の共有鍵(二段階認証)
  ADMIN_TOTP_SECRET: %q
`, totpSecret)
	}

	// 平文のパスワードと登録情報は、標準エラーに 1 度だけ。ファイルには残さない。
	fmt.Fprintln(stderr, "Secret を生成しました。次の情報は、この画面に 1 度しか表示されません。")
	fmt.Fprintln(stderr)
	fmt.Fprintf(stderr, "  管理者パスワード : %s\n", password)
	if *withTOTP {
		printTOTPRegistration(stderr, totpSecret)
	}
	fmt.Fprintln(stderr)
	if *withTOTP {
		fmt.Fprintln(stderr, "- パスワードはパスワードマネージャーに、TOTP は認証アプリに登録してください")
	} else {
		fmt.Fprintln(stderr, "- パスワードはパスワードマネージャーに登録してください。まずはパスワードだけでログインできます")
		fmt.Fprintln(stderr, "- 二段階認証は、設定が済んでから alsace-api secrets totp で共有鍵を発行し、")
		fmt.Fprintln(stderr, "  この Secret に ADMIN_TOTP_SECRET を追加して再起動すると有効になります")
	}
	fmt.Fprintln(stderr, "- この出力はファイルに残さず、kubectl create -f - に直接渡してください")
	fmt.Fprintln(stderr, "- 既存の Secret があると create は失敗します。鍵やパスワードを誤って上書きしないためで、apply は使わないでください")
	fmt.Fprintln(stderr, "- パスワードを作り直すときは、Secret を削除して再実行します(全セッションも無効になります)")
	return nil
}

// secretsTOTP は二段階認証を後付けするための共有鍵を 1 つ発行する。
// 発行しただけでは何も変わらない。認証アプリに登録し、ADMIN_TOTP_SECRET を
// 環境変数(Secret)に追加して再起動した時点で、ログインにコードも必須になる。
func secretsTOTP(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("secrets totp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "env", "出力形式: env | powershell | bash")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch *format {
	case "env", "powershell", "bash":
	default:
		return errors.New("-format は env | powershell | bash のいずれかです")
	}

	totpSecret, err := auth.NewTOTPSecret()
	if err != nil {
		return err
	}
	printEnvVars(stdout, *format, [][2]string{{"ADMIN_TOTP_SECRET", totpSecret}})

	fmt.Fprintln(stderr, "二段階認証(TOTP)の共有鍵を生成しました。次の情報は、この画面に 1 度しか表示されません。")
	fmt.Fprintln(stderr)
	printTOTPRegistration(stderr, totpSecret)
	fmt.Fprintln(stderr)
	fmt.Fprintln(stderr, "- まず認証アプリに登録し、コードが表示されることを確認してください")
	fmt.Fprintln(stderr, "- 次に ADMIN_TOTP_SECRET を環境変数(K8s なら既存の Secret)に追加して再起動してください")
	fmt.Fprintln(stderr, "  ローカルなら、既存の環境変数を保ったまま -format bash の出力を eval して API を再起動します")
	fmt.Fprintln(stderr, "- 再起動後のログインから、パスワードに加えて認証コードも必須になります")
	fmt.Fprintln(stderr, "- 登録前に再起動してしまうとログインできなくなるので、順序を守ってください。")
	fmt.Fprintln(stderr, "  万一そうなったら ADMIN_TOTP_SECRET を外して再起動すれば、パスワードのみに戻ります")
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
