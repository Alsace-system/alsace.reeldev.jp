package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

// 検証を速くするための軽いパラメータ(本番は DefaultParams)。
var testParams = Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32}

func keyEntry(t *testing.T, id string) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return id + ":" + base64.StdEncoding.EncodeToString(b)
}

// ---- password ----

func TestPasswordHashAndVerify(t *testing.T) {
	h, err := HashPasswordWith("correct horse", testParams)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=8,t=1,p=1$") {
		t.Fatalf("hash = %q", h)
	}
	if ok, err := VerifyPassword(h, "correct horse"); err != nil || !ok {
		t.Fatalf("正しいパスワード: %v %v", ok, err)
	}
	if ok, _ := VerifyPassword(h, "wrong"); ok {
		t.Fatal("誤ったパスワードが通った")
	}
	if ok, _ := VerifyPassword(h, strings.Repeat("a", MaxPasswordBytes+1)); ok {
		t.Fatal("長すぎる入力が通った")
	}
}

func TestPasswordSaltIsRandom(t *testing.T) {
	a, _ := HashPasswordWith("same", testParams)
	b, _ := HashPasswordWith("same", testParams)
	if a == b {
		t.Fatal("同じ入力で同じハッシュになっている(salt が固定)")
	}
}

func TestVerifyPasswordRejectsBadHashes(t *testing.T) {
	good, _ := HashPasswordWith("x", testParams)
	bad := []string{
		"",
		"plaintext",
		"$argon2i$v=19$m=8,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA",
		strings.Replace(good, "m=8", "m=4294967295", 1), // 巨大なメモリ指定
		strings.Replace(good, "t=1", "t=0", 1),
		strings.Replace(good, "v=19", "v=16", 1),
	}
	for _, h := range bad {
		if _, err := VerifyPassword(h, "x"); !errors.Is(err, ErrInvalidHash) {
			t.Errorf("%q: got %v", h, err)
		}
	}
}

func TestHashPasswordRejectsBadParams(t *testing.T) {
	for _, p := range []Params{
		{},
		{Memory: 8, Time: 1, Threads: 0, KeyLen: 32},
		{Memory: 1 << 30, Time: 1, Threads: 1, KeyLen: 32},
	} {
		if _, err := HashPasswordWith("x", p); err == nil {
			t.Errorf("%+v: エラーになるべき", p)
		}
	}
}

// ---- totp ----

// RFC 6238 Appendix B(SHA-1)のテストベクトル。公式は 8 桁なので下 6 桁で比べる。
func TestTOTPRFC6238Vectors(t *testing.T) {
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	cases := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
	}
	for _, c := range cases {
		got, err := TOTPCode(secret, time.Unix(c.unix, 0))
		if err != nil || got != c.want {
			t.Errorf("t=%d: got %q (%v), want %q", c.unix, got, err, c.want)
		}
	}
}

func TestVerifyTOTPWindowAndReplay(t *testing.T) {
	secret, err := NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1111111111, 0)
	cur, _ := TOTPCode(secret, now)

	step, ok := VerifyTOTP(secret, cur, now, 0)
	if !ok || step != stepOf(now) {
		t.Fatalf("現在のコード: step=%d ok=%v", step, ok)
	}
	// 同じコードの再利用は拒否される
	if _, ok := VerifyTOTP(secret, cur, now, step); ok {
		t.Fatal("リプレイが通った")
	}
	// 前後 1 ステップは許容、2 ステップ離れたものは拒否
	prev, _ := TOTPCode(secret, now.Add(-30*time.Second))
	if _, ok := VerifyTOTP(secret, prev, now, 0); !ok {
		t.Fatal("1 ステップ前は通るべき")
	}
	old, _ := TOTPCode(secret, now.Add(-90*time.Second))
	if _, ok := VerifyTOTP(secret, old, now, 0); ok {
		t.Fatal("3 ステップ前が通った")
	}
	// 形式不正
	for _, c := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := VerifyTOTP(secret, c, now, 0); ok {
			t.Errorf("%q が通った", c)
		}
	}
	// 入力に空白が混ざっていてもよい("123 456")
	spaced := cur[:3] + " " + cur[3:]
	if _, ok := VerifyTOTP(secret, spaced, now, 0); !ok {
		t.Fatal("空白入りが通らない")
	}
}

func TestProvisioningURI(t *testing.T) {
	u := ProvisioningURI("Alsace-system", "admin", "ABCDEFGH")
	for _, want := range []string{"otpauth://totp/", "secret=ABCDEFGH", "issuer=Alsace-system", "digits=6", "period=30"} {
		if !strings.Contains(u, want) {
			t.Errorf("%q を含むべき: %s", want, u)
		}
	}
}

// ---- session ----

func TestSessionLifecycle(t *testing.T) {
	keys, err := ParseSigningKeys(keyEntry(t, "k1"))
	if err != nil {
		t.Fatal(err)
	}
	m := NewSessions(keys)
	t0 := time.Unix(1_800_000_000, 0)

	tok, s, err := m.Issue(t0)
	if err != nil || s.CSRF == "" {
		t.Fatalf("issue: %v %+v", err, s)
	}
	if got, err := m.Parse(tok, t0.Add(10*time.Minute)); err != nil || got.CSRF != s.CSRF {
		t.Fatalf("10 分後: %v %+v", err, got)
	}

	// 無操作 30 分で切れる
	if _, err := m.Parse(tok, t0.Add(31*time.Minute)); !errors.Is(err, ErrExpired) {
		t.Fatalf("idle: want ErrExpired, got %v", err)
	}

	// 操作すると延びる(Refresh)。CSRF と発行時刻は変わらない
	tok2, s2, err := m.Refresh(s, t0.Add(20*time.Minute))
	if err != nil || s2.CSRF != s.CSRF || !s2.IssuedAt.Equal(s.IssuedAt) {
		t.Fatalf("refresh: %v %+v", err, s2)
	}
	if _, err := m.Parse(tok2, t0.Add(45*time.Minute)); err != nil {
		t.Fatalf("refresh 後 45 分: %v", err)
	}

	// どれだけ操作しても 8 時間で切れる
	late := t0.Add(8*time.Hour - time.Minute)
	tok3, _, _ := m.Refresh(s, late)
	if _, err := m.Parse(tok3, t0.Add(8*time.Hour+time.Second)); !errors.Is(err, ErrExpired) {
		t.Fatalf("absolute: want ErrExpired, got %v", err)
	}
}

func TestSessionRejectsTamperingAndGarbage(t *testing.T) {
	keys, _ := ParseSigningKeys(keyEntry(t, "k1"))
	m := NewSessions(keys)
	now := time.Unix(1_800_000_000, 0)
	tok, _, _ := m.Issue(now)
	parts := strings.Split(tok, ".")

	// 署名の改ざん
	badSig := parts[0] + "." + parts[1] + "." + parts[2][:len(parts[2])-2] + "AA"
	// payload の差し替え(署名はそのまま)
	forged := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"iat":1800000000,"seen":1800000000,"csrf":"x"}`)) + "." + parts[2]
	// 未知の鍵 ID
	unknownKey := "k9." + parts[1] + "." + parts[2]

	for name, in := range map[string]string{
		"空": "", "ゴミ": "abc", "区切り不足": "a.b", "署名改ざん": badSig,
		"payload差し替え": forged, "未知の鍵": unknownKey, "長すぎる": strings.Repeat("a", maxTokenLen+1),
	} {
		if _, err := m.Parse(in, now); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestSessionRejectsFutureIssuedToken(t *testing.T) {
	keys, _ := ParseSigningKeys(keyEntry(t, "k1"))
	m := NewSessions(keys)
	now := time.Unix(1_800_000_000, 0)
	tok, _, _ := m.Issue(now.Add(10 * time.Minute))
	if _, err := m.Parse(tok, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("未来発行: got %v", err)
	}
}

func TestSessionKeyRotation(t *testing.T) {
	oldKey, newKey := keyEntry(t, "k1"), keyEntry(t, "k2")
	now := time.Unix(1_800_000_000, 0)

	oldKeys, _ := ParseSigningKeys(oldKey)
	oldTok, _, _ := NewSessions(oldKeys).Issue(now)

	// 新しい鍵を先頭に足しても、古い鍵のトークンは有効
	both, err := ParseSigningKeys(newKey + "," + oldKey)
	if err != nil {
		t.Fatal(err)
	}
	m := NewSessions(both)
	if _, err := m.Parse(oldTok, now); err != nil {
		t.Fatalf("旧鍵のトークン: %v", err)
	}
	// 新規発行は新しい鍵
	newTok, _, _ := m.Issue(now)
	if !strings.HasPrefix(newTok, "k2.") {
		t.Fatalf("新規は k2 で署名されるべき: %s", newTok)
	}
	// 旧鍵を外すと、旧トークンは全部無効になる
	onlyNew, _ := ParseSigningKeys(newKey)
	if _, err := NewSessions(onlyNew).Parse(oldTok, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("旧鍵を外した後: %v", err)
	}
}

func TestParseSigningKeysErrors(t *testing.T) {
	good := keyEntry(t, "k1")
	for name, in := range map[string]string{
		"空": "", "形式不正": "nocolon", "ID不正": "bad id:" + strings.SplitN(good, ":", 2)[1],
		"base64": "k1:!!!!", "短い": "k1:" + base64.StdEncoding.EncodeToString([]byte("short")),
		"重複": good + "," + good,
	} {
		_, err := ParseSigningKeys(in)
		if err == nil {
			t.Errorf("%s: エラーになるべき", name)
			continue
		}
		if strings.Contains(err.Error(), strings.SplitN(good, ":", 2)[1]) {
			t.Errorf("%s: エラーに鍵が含まれている", name)
		}
	}
}

func TestCheckCSRF(t *testing.T) {
	s := Session{CSRF: "token"}
	if !s.CheckCSRF("token") || s.CheckCSRF("other") || s.CheckCSRF("") {
		t.Fatal("CSRF の判定が不正")
	}
	if (Session{}).CheckCSRF("") {
		t.Fatal("空同士が一致してしまう")
	}
}

// ---- limiter ----

func TestLoginLimiter(t *testing.T) {
	l := NewLoginLimiter(3, 15*time.Minute)
	t0 := time.Unix(1_800_000_000, 0)

	for i := 0; i < 3; i++ {
		if !l.Allow("1.1.1.1", t0) {
			t.Fatalf("%d 回目で拒否された", i)
		}
		l.Fail("1.1.1.1", t0)
	}
	if l.Allow("1.1.1.1", t0) {
		t.Fatal("3 回失敗後は拒否されるべき")
	}
	if !l.Allow("2.2.2.2", t0) {
		t.Fatal("別の IP は影響されない")
	}
	if !l.Allow("1.1.1.1", t0.Add(16*time.Minute)) {
		t.Fatal("window を過ぎたら解除される")
	}
	l.Fail("3.3.3.3", t0)
	l.Reset("3.3.3.3")
	if _, ok := l.fails["3.3.3.3"]; ok {
		t.Fatal("Reset で消えていない")
	}
}

// ---- authenticator ----

func newTestAuthenticator(t *testing.T) (a *Authenticator, secret string, clock *time.Time) {
	t.Helper()
	hash, err := HashPasswordWith("s3cret-pass", testParams)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ = NewTOTPSecret()
	a, err = NewAuthenticator(hash, secret, NewLoginLimiter(5, 15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	a.now = func() time.Time { return now }
	return a, secret, &now
}

func TestLoginSuccessAndFailures(t *testing.T) {
	a, secret, now := newTestAuthenticator(t)
	code, _ := TOTPCode(secret, *now)

	if err := a.Login("1.1.1.1", "wrong", code); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("パスワード誤り: %v", err)
	}
	if err := a.Login("1.1.1.1", "s3cret-pass", "000000"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("コード誤り: %v", err)
	}
	// パスワードが誤りのときにコードが消費されていない(正しい組み合わせなら通る)
	if err := a.Login("1.1.1.1", "s3cret-pass", code); err != nil {
		t.Fatalf("正しい組み合わせ: %v", err)
	}
}

func TestLoginRejectsCodeReplay(t *testing.T) {
	a, secret, now := newTestAuthenticator(t)
	code, _ := TOTPCode(secret, *now)

	if err := a.Login("1.1.1.1", "s3cret-pass", code); err != nil {
		t.Fatal(err)
	}
	if err := a.Login("1.1.1.1", "s3cret-pass", code); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("同じコードの再利用: %v", err)
	}
	// 次のステップのコードなら通る
	*now = now.Add(30 * time.Second)
	next, _ := TOTPCode(secret, *now)
	if err := a.Login("1.1.1.1", "s3cret-pass", next); err != nil {
		t.Fatalf("次のコード: %v", err)
	}
}

func TestLoginRateLimit(t *testing.T) {
	a, secret, now := newTestAuthenticator(t)

	for i := 0; i < 5; i++ {
		_ = a.Login("9.9.9.9", "wrong", "000000")
	}
	// 上限後は、正しい資格情報でも ErrRateLimited
	code, _ := TOTPCode(secret, *now)
	if err := a.Login("9.9.9.9", "s3cret-pass", code); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("want ErrRateLimited, got %v", err)
	}
	// 別の IP は影響されない
	if err := a.Login("8.8.8.8", "s3cret-pass", code); err != nil {
		t.Fatalf("別 IP: %v", err)
	}
	// 15 分後に解除
	*now = now.Add(16 * time.Minute)
	code2, _ := TOTPCode(secret, *now)
	if err := a.Login("9.9.9.9", "s3cret-pass", code2); err != nil {
		t.Fatalf("解除後: %v", err)
	}
}

func TestNewAuthenticatorValidatesCredentials(t *testing.T) {
	hash, _ := HashPasswordWith("x", testParams)
	secret, _ := NewTOTPSecret()
	l := NewLoginLimiter(5, time.Minute)

	if _, err := NewAuthenticator("garbage", secret, l); err == nil {
		t.Error("不正なハッシュを受け付けた")
	}
	if _, err := NewAuthenticator(hash, "!!!", l); err == nil {
		t.Error("不正な TOTP 鍵を受け付けた")
	}
	if a, err := NewAuthenticator(hash, secret, l); err != nil || !a.TOTPEnabled() {
		t.Errorf("正しい資格情報: %v totp=%v", err, a.TOTPEnabled())
	}
	// TOTP の鍵が空なら二段階認証なしとして作れる(初期設定用)
	if a, err := NewAuthenticator(hash, "", l); err != nil || a.TOTPEnabled() {
		t.Errorf("TOTP なし: %v totp=%v", err, a.TOTPEnabled())
	}
}

// 初期設定では認証アプリなしで入れること。コードは無視され、
// パスワードの誤りとレート制限は従来どおり効くこと。
func TestLoginPasswordOnlyWithoutTOTP(t *testing.T) {
	hash, err := HashPasswordWith("s3cret-pass", testParams)
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewAuthenticator(hash, "", NewLoginLimiter(5, 15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	a.now = func() time.Time { return now }

	if err := a.Login("1.1.1.1", "wrong", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("パスワード誤り: %v", err)
	}
	if err := a.Login("1.1.1.1", "s3cret-pass", ""); err != nil {
		t.Fatalf("パスワードのみでログインできるべき: %v", err)
	}
	// コード欄が無い画面から余分な値が来ても、判定には使わない
	if err := a.Login("1.1.1.1", "s3cret-pass", "000000"); err != nil {
		t.Fatalf("コードは無視されるべき: %v", err)
	}

	// レート制限は TOTP なしでも効く
	for i := 0; i < 5; i++ {
		_ = a.Login("9.9.9.9", "wrong", "")
	}
	if err := a.Login("9.9.9.9", "s3cret-pass", ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("want ErrRateLimited, got %v", err)
	}
}
