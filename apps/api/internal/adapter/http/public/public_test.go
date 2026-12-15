package public_test

import (
	"context"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/adapter/http/public"
	"alsace.reeldev.jp/apps/api/internal/adapter/markdown"
	"alsace.reeldev.jp/apps/api/internal/adapter/sqlite"
	"alsace.reeldev.jp/apps/api/internal/contract"
	"alsace.reeldev.jp/apps/api/internal/usecase/content"
	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

const specPath = "../../../../../../api/openapi.yaml"

type fixture struct {
	h    *public.Handler
	svc  *content.Service
	proj *project.Service
	spec *contract.Spec
}

func newFixture(t *testing.T, render func(string) (template.HTML, error)) *fixture {
	t.Helper()
	spec, err := contract.Load(specPath)
	if err != nil {
		t.Fatalf("契約を読めません(%s): %v", specPath, err)
	}
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := sqlite.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	svc := content.New(sqlite.NewContentStore(db), content.DefaultTexts(), content.DefaultPages())
	proj := project.New(sqlite.NewProjectStore(db))
	if render == nil {
		render = markdown.Render
	}
	h, err := public.New(public.Deps{
		Content: svc, Projects: proj, Render: render,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{h: h, svc: svc, proj: proj, spec: spec}
}

func (f *fixture) do(method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	return rec
}

// conforms は、応答が契約に合うことを確認する。
// 契約の path はテンプレート表記(/api/v1/pages/{slug})なので、実際の URL を渡されたときは変換する。
func (f *fixture) conforms(t *testing.T, tmpl string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if strings.HasPrefix(tmpl, "/api/v1/pages/") {
		tmpl = "/api/v1/pages/{slug}"
	}
	if strings.HasPrefix(tmpl, "/api/v1/projects/") {
		tmpl = "/api/v1/projects/{slug}"
	}
	if err := f.spec.ValidateResponse(tmpl, "GET", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()); err != nil {
		t.Errorf("契約違反: %v\n本文: %s", err, rec.Body.String())
	}
}

func TestSiteTextsReturnsAllKeysWithDefaults(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.do(http.MethodGet, "/api/v1/site-texts", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	f.conforms(t, "/api/v1/site-texts", rec)

	for _, d := range content.DefaultTexts() {
		if !strings.Contains(rec.Body.String(), d.Key) {
			t.Errorf("キー %s が無い", d.Key)
		}
	}
	if rec.Header().Get("ETag") == "" || !strings.Contains(rec.Header().Get("Cache-Control"), "max-age") {
		t.Errorf("ETag / Cache-Control が無い: %v", rec.Header())
	}
}

func TestSiteTextsReflectEdits(t *testing.T) {
	f := newFixture(t, nil)
	if err := f.svc.SetText(context.Background(), "home.lead", "編集した文言"); err != nil {
		t.Fatal(err)
	}
	rec := f.do(http.MethodGet, "/api/v1/site-texts", nil)
	f.conforms(t, "/api/v1/site-texts", rec)
	if !strings.Contains(rec.Body.String(), "編集した文言") {
		t.Fatalf("編集が反映されていない: %s", rec.Body.String())
	}
}

func TestETagAndConditionalRequests(t *testing.T) {
	f := newFixture(t, nil)
	first := f.do(http.MethodGet, "/api/v1/site-texts", nil)
	etag := first.Header().Get("ETag")

	for name, header := range map[string]string{
		"一致":          etag,
		"弱い検証子":       "W/" + etag,
		"複数候補の中に一致":   `"other", ` + etag,
		"ワイルドカード":     "*",
	} {
		rec := f.do(http.MethodGet, "/api/v1/site-texts", map[string]string{"If-None-Match": header})
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Errorf("%s: status=%d body=%q", name, rec.Code, rec.Body.String())
		}
		f.conforms(t, "/api/v1/site-texts", rec)
		if rec.Header().Get("ETag") != etag {
			t.Errorf("%s: 304 にも ETag を付けるべき", name)
		}
	}

	if rec := f.do(http.MethodGet, "/api/v1/site-texts", map[string]string{"If-None-Match": `"stale"`}); rec.Code != http.StatusOK {
		t.Errorf("不一致は 200 のはず: %d", rec.Code)
	}

	// 内容が変わると ETag も変わり、古い ETag では 200 が返る
	if err := f.svc.SetText(context.Background(), "home.lead", "変更"); err != nil {
		t.Fatal(err)
	}
	rec := f.do(http.MethodGet, "/api/v1/site-texts", map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == etag {
		t.Errorf("変更後: status=%d etag=%q", rec.Code, rec.Header().Get("ETag"))
	}
}

func TestPageDefaultThenEdited(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()

	rec := f.do(http.MethodGet, "/api/v1/pages/about", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	f.conforms(t, "/api/v1/pages/about", rec)
	body := rec.Body.String()
	// Markdown が HTML に変換されている。updatedAt は null
	for _, want := range []string{`"slug":"about"`, `"updatedAt":null`, "\\u003cp\\u003e"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q を含むべき:\n%s", want, body)
		}
	}

	if err := f.svc.SetPage(ctx, "about", "新しい About", "## 見出し\n\n本文"); err != nil {
		t.Fatal(err)
	}
	rec = f.do(http.MethodGet, "/api/v1/pages/about", nil)
	f.conforms(t, "/api/v1/pages/about", rec)
	body = rec.Body.String()
	if !strings.Contains(body, "新しい About") || strings.Contains(body, `"updatedAt":null`) {
		t.Errorf("編集後の応答が不正:\n%s", body)
	}
}

func TestPageDoesNotLeakRawHTMLOrMarkdown(t *testing.T) {
	f := newFixture(t, nil)
	if err := f.svc.SetPage(context.Background(), "about", "題", `<script>alert(1)</script> [x](javascript:alert(1))`); err != nil {
		t.Fatal(err)
	}
	rec := f.do(http.MethodGet, "/api/v1/pages/about", nil)
	f.conforms(t, "/api/v1/pages/about", rec)
	body := strings.ToLower(rec.Body.String())
	for _, bad := range []string{"<script", "\\u003cscript", "javascript:"} {
		if strings.Contains(body, bad) {
			t.Errorf("応答に %q が残っている:\n%s", bad, rec.Body.String())
		}
	}
}

func TestPageConditionalRequest(t *testing.T) {
	f := newFixture(t, nil)
	etag := f.do(http.MethodGet, "/api/v1/pages/about", nil).Header().Get("ETag")
	rec := f.do(http.MethodGet, "/api/v1/pages/about", map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("status = %d", rec.Code)
	}
	f.conforms(t, "/api/v1/pages/about", rec)
}

func TestUnknownPageIs404Problem(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.do(http.MethodGet, "/api/v1/pages/nope", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	f.conforms(t, "/api/v1/pages/{slug}", rec) // path は契約のテンプレート表記
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("エラーをキャッシュさせない: %q", rec.Header().Get("Cache-Control"))
	}
}

func TestRenderFailureIs500WithoutDetails(t *testing.T) {
	f := newFixture(t, func(string) (template.HTML, error) { return "", errors.New("内部の事情: secret-detail") })
	rec := f.do(http.MethodGet, "/api/v1/pages/about", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	f.conforms(t, "/api/v1/pages/{slug}", rec)
	if strings.Contains(rec.Body.String(), "secret-detail") {
		t.Fatal("内部エラーの詳細が応答に漏れている")
	}
}

func TestOtherPathsAndMethods(t *testing.T) {
	f := newFixture(t, nil)

	rec := f.do(http.MethodGet, "/api/v1/nope", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("未知のパス: %d", rec.Code)
	}
	if err := f.spec.ValidateSchema("Problem", rec.Body.Bytes()); err != nil {
		t.Errorf("404 の本文が Problem に合わない: %v", err)
	}

	for _, p := range []string{"/api/v1/site-texts", "/api/v1/pages/about"} {
		rec := f.do(http.MethodPost, p, nil)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
			t.Errorf("POST %s: status=%d allow=%q", p, rec.Code, rec.Header().Get("Allow"))
		}
		if err := f.spec.ValidateSchema("Problem", rec.Body.Bytes()); err != nil {
			t.Errorf("405 の本文が Problem に合わない: %v", err)
		}
	}
}
