package admin_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"alsace.reeldev.jp/apps/api/internal/adapter/http/admin"
	"alsace.reeldev.jp/apps/api/internal/usecase/audit"
	"alsace.reeldev.jp/apps/api/internal/usecase/auth"
	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

const testPassword = "pw-correct-1234"

type memAudit struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (m *memAudit) Append(_ context.Context, e audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, e)
	return nil
}

func (m *memAudit) Recent(_ context.Context, limit int) ([]audit.Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]audit.Entry, 0, len(m.entries))
	for i := len(m.entries) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, m.entries[i])
	}
	return out, nil
}

// memProjects は project.Store のテスト用実装。
type memProjects struct {
	mu    sync.Mutex
	items map[string]project.Project
}

func newMemProjects() *memProjects { return &memProjects{items: map[string]project.Project{}} }

func (m *memProjects) List(context.Context) ([]project.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]project.Project, 0, len(m.items))
	for _, p := range m.items {
		out = append(out, p)
	}
	return out, nil
}

func (m *memProjects) Get(_ context.Context, slug string) (project.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.items[slug]
	if !ok {
		return project.Project{}, project.ErrNotFound
	}
	return p, nil
}

func (m *memProjects) Create(_ context.Context, p project.Project) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[p.Slug]; ok {
		return project.ErrExists
	}
	m.items[p.Slug] = p
	return nil
}

func (m *memProjects) Update(_ context.Context, p project.Project) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[p.Slug]; !ok {
		return project.ErrNotFound
	}
	m.items[p.Slug] = p
	return nil
}

func (m *memProjects) Delete(_ context.Context, slug string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[slug]; !ok {
		return project.ErrNotFound
	}
	delete(m.items, slug)
	return nil
}

func (m *memAudit) actions() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var a []string
	for _, e := range m.entries {
		a = append(a, e.Action)
	}
	return a
}

type env struct {
	h      *admin.Handler
	audit  *memAudit
	secret string
}

func newEnv(t *testing.T, cfg admin.Config) *env {
	t.Helper()
	return newEnvWithTOTP(t, cfg, true)
}

// newEnvWithTOTP は withTOTP=false で、二段階認証をまだ導入していない初期設定を再現する。
func newEnvWithTOTP(t *testing.T, cfg admin.Config, withTOTP bool) *env {
	t.Helper()
	hash, err := auth.HashPasswordWith(testPassword, auth.Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32})
	if err != nil {
		t.Fatal(err)
	}
	secret := ""
	if withTOTP {
		secret, err = auth.NewTOTPSecret()
		if err != nil {
			t.Fatal(err)
		}
	}
	authn, err := auth.NewAuthenticator(hash, secret, auth.NewLoginLimiter(5, 15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := auth.ParseSigningKeys("k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	ma := &memAudit{}
	tc, rn := testContent()
	h, err := admin.New(admin.Deps{
		Content:  tc,
		Projects: project.New(newMemProjects()),
		Render:   rn,
		Auth:     authn,
		Sessions: auth.NewSessions(keys),
		Audit:    audit.New(ma),
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return &env{h: h, audit: ma, secret: secret}
}

func (e *env) code(t *testing.T) string {
	t.Helper()
	c, err := auth.TOTPCode(e.secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (e *env) do(r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func get(path string, c *http.Cookie) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = "192.0.2.10:5555"
	if c != nil {
		r.AddCookie(c)
	}
	return r
}

// post は同一オリジンのフォーム送信を再現する。
func post(path string, form url.Values, c *http.Cookie, hdr map[string]string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	r.RemoteAddr = "192.0.2.10:5555"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if hdr == nil {
		hdr = map[string]string{"Sec-Fetch-Site": "same-origin"}
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	if c != nil {
		r.AddCookie(c)
	}
	return r
}

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if strings.HasSuffix(c.Name, "alsace_admin") && c.MaxAge >= 0 && c.Value != "" {
			return c
		}
	}
	return nil
}

func (e *env) login(t *testing.T) *http.Cookie {
	t.Helper()
	rec := e.do(post("/admin/login", url.Values{"password": {testPassword}, "code": {e.code(t)}}, nil, nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login status = %d", rec.Code)
	}
	c := sessionCookie(rec)
	if c == nil {
		t.Fatal("セッション Cookie が発行されていない")
	}
	return c
}

func TestUnauthenticatedIsRedirectedToLogin(t *testing.T) {
	e := newEnv(t, admin.Config{})
	rec := e.do(get("/admin/", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestLoginPageAndSecurityHeaders(t *testing.T) {
	e := newEnv(t, admin.Config{})
	rec := e.do(get("/admin/login", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	h := rec.Header()
	if !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("CSP = %q", h.Get("Content-Security-Policy"))
	}
	for k, want := range map[string]string{
		"X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store",
	} {
		if h.Get(k) != want {
			t.Errorf("%s = %q", k, h.Get(k))
		}
	}
	if !strings.Contains(h.Get("X-Robots-Tag"), "noindex") {
		t.Errorf("X-Robots-Tag = %q", h.Get("X-Robots-Tag"))
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="password"`) || !strings.Contains(body, `name="code"`) {
		t.Fatal("フォームが無い")
	}
}

func TestStylesheetIsServed(t *testing.T) {
	e := newEnv(t, admin.Config{})
	rec := e.do(get("/admin/static/admin.css", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestLoginRejectsCrossSiteAndMissingOrigin(t *testing.T) {
	e := newEnv(t, admin.Config{})
	form := url.Values{"password": {testPassword}, "code": {e.code(t)}}

	for name, hdr := range map[string]map[string]string{
		"Origin なし":          {"X-Dummy": "1"},
		"cross-site":         {"Sec-Fetch-Site": "cross-site"},
		"same-site(別サブドメイン)": {"Sec-Fetch-Site": "same-site"},
		"Origin 不一致":         {"Origin": "https://evil.example"},
	} {
		rec := e.do(post("/admin/login", form, nil, hdr))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d", name, rec.Code)
		}
		if sessionCookie(rec) != nil {
			t.Errorf("%s: Cookie が発行された", name)
		}
	}

	// Origin が Host と一致していれば通る(Sec-Fetch-Site を送らない古いブラウザ向け)
	r := post("/admin/login", form, nil, map[string]string{"Origin": "http://example.com"})
	r.Host = "example.com"
	if rec := e.do(r); rec.Code != http.StatusSeeOther {
		t.Errorf("Origin 一致: status = %d", rec.Code)
	}
}

func TestLoginFailureGivesGenericErrorAndNoCookie(t *testing.T) {
	e := newEnv(t, admin.Config{})

	for name, form := range map[string]url.Values{
		"パスワード誤り": {"password": {"wrong"}, "code": {e.code(t)}},
		"コード誤り":   {"password": {testPassword}, "code": {"000000"}},
	} {
		rec := e.do(post("/admin/login", form, nil, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d", name, rec.Code)
		}
		if sessionCookie(rec) != nil {
			t.Errorf("%s: Cookie が発行された", name)
		}
		if !strings.Contains(rec.Body.String(), "ログインできませんでした") {
			t.Errorf("%s: 汎用メッセージが無い", name)
		}
		// どちらが誤りかを画面に出さない
		if strings.Contains(rec.Body.String(), "パスワードが") || strings.Contains(rec.Body.String(), "コードが") {
			t.Errorf("%s: 誤りの内訳が漏れている", name)
		}
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t, admin.Config{})
	form := url.Values{"password": {"wrong"}, "code": {"000000"}}

	for i := 0; i < 5; i++ {
		if rec := e.do(post("/admin/login", form, nil, nil)); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%d 回目: status = %d", i+1, rec.Code)
		}
	}
	if rec := e.do(post("/admin/login", form, nil, nil)); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("6 回目: status = %d", rec.Code)
	}
	// 上限後は、正しい資格情報でも通らない
	good := url.Values{"password": {testPassword}, "code": {e.code(t)}}
	rec := e.do(post("/admin/login", good, nil, nil))
	if rec.Code != http.StatusTooManyRequests || sessionCookie(rec) != nil {
		t.Fatalf("上限後の正しい資格情報: status=%d", rec.Code)
	}
}

func TestFullFlow(t *testing.T) {
	e := newEnv(t, admin.Config{})
	cookie := e.login(t)

	// Cookie の属性
	if cookie.Name != "alsace_admin" {
		t.Errorf("name = %q", cookie.Name)
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/admin" {
		t.Errorf("cookie = %+v", cookie)
	}

	// ダッシュボード。監査ログと CSRF トークンが出る
	rec := e.do(get("/admin/", cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "login.success") {
		t.Error("監査ログに login.success が無い")
	}
	m := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("CSRF トークンが無い")
	}
	csrf := m[1]

	// CSRF なしのログアウトは拒否
	if rec := e.do(post("/admin/logout", url.Values{}, cookie, nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("CSRF なし: status = %d", rec.Code)
	}
	// 誤った CSRF も拒否
	if rec := e.do(post("/admin/logout", url.Values{"csrf": {"nope"}}, cookie, nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("CSRF 誤り: status = %d", rec.Code)
	}
	// 正しい CSRF なら成功し、Cookie が消える
	rec = e.do(post("/admin/logout", url.Values{"csrf": {csrf}}, cookie, nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("logout: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	var cleared bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == "alsace_admin" && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Error("ログアウトで Cookie が消されていない")
	}

	got := strings.Join(e.audit.actions(), ",")
	if got != "login.success,logout" {
		t.Errorf("audit actions = %q", got)
	}
}

func TestLogoutRejectsCrossSite(t *testing.T) {
	e := newEnv(t, admin.Config{})
	cookie := e.login(t)
	rec := e.do(post("/admin/logout", url.Values{"csrf": {"x"}}, cookie, map[string]string{"Sec-Fetch-Site": "cross-site"}))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestTamperedCookieIsRejected(t *testing.T) {
	e := newEnv(t, admin.Config{})
	cookie := e.login(t)
	bad := &http.Cookie{Name: cookie.Name, Value: cookie.Value[:len(cookie.Value)-3] + "AAA"}
	if rec := e.do(get("/admin/", bad)); rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestLoginPageRedirectsWhenAlreadyLoggedIn(t *testing.T) {
	e := newEnv(t, admin.Config{})
	cookie := e.login(t)
	rec := e.do(get("/admin/login", cookie))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestSecureCookieConfig(t *testing.T) {
	e := newEnv(t, admin.Config{CookieSecure: true})
	cookie := e.login(t)
	if cookie.Name != "__Secure-alsace_admin" || !cookie.Secure {
		t.Fatalf("cookie = %+v", cookie)
	}
}

func TestUnknownAdminPathIs404(t *testing.T) {
	e := newEnv(t, admin.Config{})
	if rec := e.do(get("/admin/nope", nil)); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
}

// 初期設定(TOTP 未導入)では、コード欄を出さずパスワードのみで入れること。
// ダッシュボードでは未導入であることと、後付けの手順が見えること。
func TestLoginPasswordOnlyBeforeTOTPSetup(t *testing.T) {
	e := newEnvWithTOTP(t, admin.Config{}, false)

	rec := e.do(get("/admin/login", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="password"`) {
		t.Fatal("パスワード欄が無い")
	}
	if strings.Contains(body, `name="code"`) {
		t.Fatal("TOTP 未導入なのにコード欄が出ている")
	}

	// パスワード誤りは従来どおり汎用エラー
	rec = e.do(post("/admin/login", url.Values{"password": {"wrong"}}, nil, nil))
	if rec.Code != http.StatusUnauthorized || sessionCookie(rec) != nil {
		t.Fatalf("パスワード誤り: status=%d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `name="code"`) {
		t.Fatal("失敗時の再表示でもコード欄は出ないべき")
	}

	// パスワードのみでログインできる
	rec = e.do(post("/admin/login", url.Values{"password": {testPassword}}, nil, nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login status = %d", rec.Code)
	}
	cookie := sessionCookie(rec)
	if cookie == nil {
		t.Fatal("セッション Cookie が発行されていない")
	}

	rec = e.do(get("/admin/", cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard status = %d", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, "二段階認証は未導入") || !strings.Contains(body, "secrets totp") {
		t.Fatal("ダッシュボードに未導入の案内が無い")
	}
}

// TOTP 導入後はコード必須のままであること(既存環境の挙動を変えない)。
func TestDashboardShowsTOTPEnabled(t *testing.T) {
	e := newEnv(t, admin.Config{})
	cookie := e.login(t)
	rec := e.do(get("/admin/", cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "二段階認証: 有効") {
		t.Fatal("ダッシュボードに有効表示が無い")
	}
	// コードなしでは入らない
	rec = e.do(post("/admin/login", url.Values{"password": {testPassword}}, nil, nil))
	if rec.Code != http.StatusUnauthorized || sessionCookie(rec) != nil {
		t.Fatalf("コードなし: status=%d", rec.Code)
	}
}

func TestClientIP(t *testing.T) {
	mk := func(remote string, xff ...string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remote
		for _, v := range xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		return r
	}
	cases := []struct {
		name string
		r    *http.Request
		hops int
		want string
	}{
		{"hops=0 は XFF を無視", mk("10.0.0.1:1", "203.0.113.9"), 0, "10.0.0.1"},
		{"hops=1 は右端", mk("10.0.0.1:1", "203.0.113.9"), 1, "203.0.113.9"},
		{"偽装された左側は無視", mk("10.0.0.1:1", "6.6.6.6, 203.0.113.9"), 1, "203.0.113.9"},
		{"hops=2", mk("10.0.0.1:1", "203.0.113.9, 10.0.0.5"), 2, "203.0.113.9"},
		{"ヘッダが複数行でも結合", mk("10.0.0.1:1", "6.6.6.6", "203.0.113.9"), 1, "203.0.113.9"},
		{"段数に足りない", mk("10.0.0.1:1", "203.0.113.9"), 2, "10.0.0.1"},
		{"IP として不正", mk("10.0.0.1:1", "not-an-ip"), 1, "10.0.0.1"},
		{"ヘッダなし", mk("10.0.0.1:1"), 1, "10.0.0.1"},
		{"IPv6", mk("[2001:db8::1]:443"), 0, "2001:db8::1"},
	}
	for _, c := range cases {
		if got := admin.ClientIP(c.r, c.hops); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
