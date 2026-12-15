package admin_test

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/adapter/http/admin"
	"alsace.reeldev.jp/apps/api/internal/usecase/content"
)

func adminConfig() admin.Config { return admin.Config{} }

// ---- テスト用の保存先と Markdown 変換 ----

type memContent struct {
	mu    sync.Mutex
	texts map[string]content.StoredText
	pages map[string]content.StoredPage
}

func (m *memContent) ListTexts(context.Context) ([]content.StoredText, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []content.StoredText
	for _, t := range m.texts {
		out = append(out, t)
	}
	return out, nil
}
func (m *memContent) PutText(_ context.Context, t content.StoredText) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.texts[t.Key] = t
	return nil
}
func (m *memContent) DeleteText(_ context.Context, k string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.texts, k)
	return nil
}
func (m *memContent) ListPages(context.Context) ([]content.StoredPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []content.StoredPage
	for _, p := range m.pages {
		out = append(out, p)
	}
	return out, nil
}
func (m *memContent) GetPage(_ context.Context, slug string) (content.StoredPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pages[slug]
	if !ok {
		return content.StoredPage{}, content.ErrNotFound
	}
	return p, nil
}
func (m *memContent) PutPage(_ context.Context, p content.StoredPage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pages[p.Slug] = p
	return nil
}
func (m *memContent) DeletePage(_ context.Context, slug string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pages, slug)
	return nil
}

// testContent は、本番と同じ一覧(DefaultTexts / DefaultPages)を使うサービスと、
// 変換結果が分かりやすいだけの Markdown 変換(テスト用)を返す。
func testContent() (*content.Service, func(string) (template.HTML, error)) {
	st := &memContent{texts: map[string]content.StoredText{}, pages: map[string]content.StoredPage{}}
	svc := content.New(st, content.DefaultTexts(), content.DefaultPages())
	render := func(s string) (template.HTML, error) {
		return template.HTML("<div data-md>" + template.HTMLEscapeString(s) + "</div>"), nil
	}
	return svc, render
}

var csrfRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func (e *env) csrf(t *testing.T, c *http.Cookie) string {
	t.Helper()
	m := csrfRe.FindStringSubmatch(e.do(get("/admin/", c)).Body.String())
	if m == nil {
		t.Fatal("CSRF トークンが取れない")
	}
	return m[1]
}

func (e *env) postForm(path string, c *http.Cookie, form url.Values) *http.Response {
	return e.do(post(path, form, c, nil)).Result()
}

// ---- テスト ----

func TestContentPagesRequireLogin(t *testing.T) {
	e := newEnv(t, adminConfig())
	for _, p := range []string{"/admin/texts", "/admin/pages", "/admin/pages/about"} {
		rec := e.do(get(p, nil))
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
			t.Errorf("GET %s: status=%d location=%q", p, rec.Code, rec.Header().Get("Location"))
		}
	}
	for _, p := range []string{"/admin/texts/home.lead", "/admin/pages/about"} {
		rec := e.do(post(p, url.Values{"value": {"x"}}, nil, nil))
		if rec.Code != http.StatusSeeOther {
			t.Errorf("POST %s: status=%d", p, rec.Code)
		}
	}
}

func TestNavOnlyWhenLoggedIn(t *testing.T) {
	e := newEnv(t, adminConfig())
	if body := e.do(get("/admin/login", nil)).Body.String(); strings.Contains(body, "/admin/texts") {
		t.Error("ログイン前の画面にメニューが出ている")
	}
	cookie := e.login(t)
	body := e.do(get("/admin/", cookie)).Body.String()
	for _, want := range []string{`href="/admin/texts"`, `href="/admin/pages"`} {
		if !strings.Contains(body, want) {
			t.Errorf("ダッシュボードに %s が無い", want)
		}
	}
}

func TestTextEditFlow(t *testing.T) {
	e := newEnv(t, adminConfig())
	cookie := e.login(t)
	csrf := e.csrf(t, cookie)

	body := e.do(get("/admin/texts", cookie)).Body.String()
	if !strings.Contains(body, "表紙: リード文") || strings.Contains(body, "変更済み") {
		t.Fatalf("初期表示が不正:\n%s", body)
	}

	// 保存
	res := e.postForm("/admin/texts/home.lead", cookie, url.Values{"csrf": {csrf}, "action": {"save"}, "value": {"新しいリード文です。"}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/admin/texts?saved=home.lead" {
		t.Fatalf("save: status=%d location=%q", res.StatusCode, res.Header.Get("Location"))
	}
	body = e.do(get("/admin/texts?saved=home.lead", cookie)).Body.String()
	for _, want := range []string{"新しいリード文です。", "変更済み", "保存しました: 表紙: リード文"} {
		if !strings.Contains(body, want) {
			t.Errorf("保存後の画面に %q が無い", want)
		}
	}

	// 既定に戻す
	res = e.postForm("/admin/texts/home.lead", cookie, url.Values{"csrf": {csrf}, "action": {"reset"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("reset: status=%d", res.StatusCode)
	}
	body = e.do(get("/admin/texts", cookie)).Body.String()
	if strings.Contains(body, "変更済み") || strings.Contains(body, "新しいリード文です。") {
		t.Error("既定に戻っていない")
	}
}

func TestTextPostGuards(t *testing.T) {
	e := newEnv(t, adminConfig())
	cookie := e.login(t)
	csrf := e.csrf(t, cookie)
	form := func(c string) url.Values { return url.Values{"csrf": {c}, "action": {"save"}, "value": {"x"}} }

	if res := e.postForm("/admin/texts/home.lead", cookie, form("")); res.StatusCode != http.StatusForbidden {
		t.Errorf("CSRF なし: %d", res.StatusCode)
	}
	if res := e.postForm("/admin/texts/home.lead", cookie, form("wrong")); res.StatusCode != http.StatusForbidden {
		t.Errorf("CSRF 誤り: %d", res.StatusCode)
	}
	cross := e.do(post("/admin/texts/home.lead", form(csrf), cookie, map[string]string{"Sec-Fetch-Site": "cross-site"}))
	if cross.Code != http.StatusForbidden {
		t.Errorf("cross-site: %d", cross.Code)
	}
	if res := e.postForm("/admin/texts/no.such.key", cookie, form(csrf)); res.StatusCode != http.StatusNotFound {
		t.Errorf("未知のキー: %d", res.StatusCode)
	}
	// どれも保存されていない
	if body := e.do(get("/admin/texts", cookie)).Body.String(); strings.Contains(body, "変更済み") {
		t.Error("拒否されたはずの変更が保存された")
	}
}

func TestTextValidationError(t *testing.T) {
	e := newEnv(t, adminConfig())
	cookie := e.login(t)
	csrf := e.csrf(t, cookie)

	res := e.do(post("/admin/texts/home.lead", url.Values{"csrf": {csrf}, "value": {strings.Repeat("あ", 201)}}, cookie, nil))
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", res.Code)
	}
	if body := res.Body.String(); !strings.Contains(body, "200 文字以内") || !strings.Contains(body, "表紙: リード文") {
		t.Errorf("エラー表示が不正:\n%s", body)
	}
}

func TestTextOutputIsEscaped(t *testing.T) {
	e := newEnv(t, adminConfig())
	cookie := e.login(t)
	csrf := e.csrf(t, cookie)

	evil := `"><script>alert(1)</script>`
	res := e.postForm("/admin/texts/home.projects_heading", cookie, url.Values{"csrf": {csrf}, "value": {evil}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", res.StatusCode)
	}
	body := e.do(get("/admin/texts", cookie)).Body.String()
	if strings.Contains(body, "<script>alert(1)") {
		t.Fatal("入力がエスケープされずに出力された")
	}
	if !strings.Contains(body, "&lt;script&gt;") && !strings.Contains(body, "&#34;&gt;&lt;script&gt;") {
		t.Error("エスケープされた形で表示されていない")
	}
}

func TestPageEditFlow(t *testing.T) {
	e := newEnv(t, adminConfig())
	cookie := e.login(t)
	csrf := e.csrf(t, cookie)

	// 初期表示は既定の本文
	body := e.do(get("/admin/pages/about", cookie)).Body.String()
	if !strings.Contains(body, "インフラ開発を行っています") || strings.Contains(body, "変更済み") {
		t.Fatalf("初期表示が不正:\n%s", body)
	}

	// プレビューは保存しない
	res := e.do(post("/admin/pages/about", url.Values{
		"csrf": {csrf}, "action": {"preview"}, "title": {"試しの題"}, "body": {"試しの本文 **強調**"},
	}, cookie, nil))
	if res.Code != http.StatusOK {
		t.Fatalf("preview status = %d", res.Code)
	}
	if b := res.Body.String(); !strings.Contains(b, "プレビュー(まだ保存されていません)") || !strings.Contains(b, "data-md") {
		t.Errorf("プレビューが出ていない:\n%s", b)
	}
	if b := e.do(get("/admin/pages/about", cookie)).Body.String(); strings.Contains(b, "試しの本文") {
		t.Fatal("プレビューで保存されてしまった")
	}

	// 保存
	r := e.postForm("/admin/pages/about", cookie, url.Values{
		"csrf": {csrf}, "action": {"save"}, "title": {"新しい About"}, "body": {"新しい本文"},
	})
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != "/admin/pages/about?saved=1" {
		t.Fatalf("save: status=%d location=%q", r.StatusCode, r.Header.Get("Location"))
	}
	b := e.do(get("/admin/pages/about?saved=1", cookie)).Body.String()
	for _, want := range []string{"新しい本文", "新しい About", "変更済み", "保存しました"} {
		if !strings.Contains(b, want) {
			t.Errorf("保存後の画面に %q が無い", want)
		}
	}
	if list := e.do(get("/admin/pages", cookie)).Body.String(); !strings.Contains(list, "変更済み") {
		t.Error("一覧に変更済みが出ていない")
	}

	// 既定に戻す
	r = e.postForm("/admin/pages/about", cookie, url.Values{"csrf": {csrf}, "action": {"reset"}})
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != "/admin/pages/about?saved=reset" {
		t.Fatalf("reset: status=%d location=%q", r.StatusCode, r.Header.Get("Location"))
	}
	if b := e.do(get("/admin/pages/about", cookie)).Body.String(); strings.Contains(b, "新しい本文") || !strings.Contains(b, "インフラ開発を行っています") {
		t.Error("既定に戻っていない")
	}
}

func TestPageValidationKeepsInput(t *testing.T) {
	e := newEnv(t, adminConfig())
	cookie := e.login(t)
	csrf := e.csrf(t, cookie)

	for _, action := range []string{"save", "preview"} {
		res := e.do(post("/admin/pages/about", url.Values{
			"csrf": {csrf}, "action": {action}, "title": {" "}, "body": {"消えてはいけない本文"},
		}, cookie, nil))
		if res.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d", action, res.Code)
		}
		b := res.Body.String()
		if !strings.Contains(b, "タイトルは必須") || !strings.Contains(b, "消えてはいけない本文") {
			t.Errorf("%s: エラーか入力の保持が不正:\n%s", action, b)
		}
	}
}

func TestPageGuardsAndUnknownSlug(t *testing.T) {
	e := newEnv(t, adminConfig())
	cookie := e.login(t)
	csrf := e.csrf(t, cookie)
	form := url.Values{"csrf": {csrf}, "action": {"save"}, "title": {"x"}, "body": {"y"}}

	if rec := e.do(get("/admin/pages/nope", cookie)); rec.Code != http.StatusNotFound {
		t.Errorf("未知のページ GET: %d", rec.Code)
	}
	if res := e.postForm("/admin/pages/nope", cookie, form); res.StatusCode != http.StatusNotFound {
		t.Errorf("未知のページ POST: %d", res.StatusCode)
	}
	if res := e.postForm("/admin/pages/about", cookie, url.Values{"action": {"save"}, "title": {"x"}, "body": {"y"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("CSRF なし: %d", res.StatusCode)
	}
	cross := e.do(post("/admin/pages/about", form, cookie, map[string]string{"Sec-Fetch-Site": "cross-site"}))
	if cross.Code != http.StatusForbidden {
		t.Errorf("cross-site: %d", cross.Code)
	}
}

func TestContentEditsAreAudited(t *testing.T) {
	e := newEnv(t, adminConfig())
	cookie := e.login(t)
	csrf := e.csrf(t, cookie)

	const secretValue = "監査ログに出てはいけない文言ABC"
	e.postForm("/admin/texts/home.lead", cookie, url.Values{"csrf": {csrf}, "value": {secretValue}})
	e.postForm("/admin/texts/home.lead", cookie, url.Values{"csrf": {csrf}, "action": {"reset"}})
	e.postForm("/admin/pages/about", cookie, url.Values{"csrf": {csrf}, "action": {"save"}, "title": {"題"}, "body": {secretValue}})
	e.postForm("/admin/pages/about", cookie, url.Values{"csrf": {csrf}, "action": {"reset"}})

	want := map[string]bool{
		"text.update|text:home.lead": false, "text.reset|text:home.lead": false,
		"page.update|page:about": false, "page.reset|page:about": false,
	}
	e.audit.mu.Lock()
	defer e.audit.mu.Unlock()
	for _, en := range e.audit.entries {
		want[en.Action+"|"+en.Target] = true
		if strings.Contains(en.Action+en.Target+en.Actor, "ABC") {
			t.Errorf("監査ログに値が含まれている: %+v", en)
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("監査ログに %s が無い", k)
		}
	}
}
