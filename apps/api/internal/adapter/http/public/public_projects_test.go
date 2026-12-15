package public_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

func (f *fixture) addProject(t *testing.T, slug string, order int, published bool, body string) {
	t.Helper()
	if _, err := f.proj.Create(context.Background(), project.Input{
		Slug: slug, Title: "題 " + slug, Summary: "概要 " + slug, Status: "ACTIVE",
		Stack: "Go", Body: body, Order: order, Published: published,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProjectsEmptyIsEmptyArrayNotNull(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.do(http.MethodGet, "/api/v1/projects", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	f.conforms(t, "/api/v1/projects", rec)
	if strings.TrimSpace(rec.Body.String()) != `{"projects":[]}` {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestProjectsListsOnlyPublishedInOrder(t *testing.T) {
	f := newFixture(t, nil)
	f.addProject(t, "second", 20, true, "")
	f.addProject(t, "first", 10, true, "## 詳細")
	f.addProject(t, "hidden", 1, false, "秘密")

	rec := f.do(http.MethodGet, "/api/v1/projects", nil)
	f.conforms(t, "/api/v1/projects", rec)
	body := rec.Body.String()

	if strings.Contains(body, "hidden") || strings.Contains(body, "秘密") {
		t.Fatalf("非公開が含まれている:\n%s", body)
	}
	if strings.Index(body, `"slug":"first"`) > strings.Index(body, `"slug":"second"`) {
		t.Errorf("表示順が違う:\n%s", body)
	}
	// 詳細があるものだけ hasDetail が true。詳細の本文そのものは一覧に含めない
	if !strings.Contains(body, `"slug":"first","title":"題 first","summary":"概要 first","status":"ACTIVE","stack":"Go","hasDetail":true`) ||
		!strings.Contains(body, `"slug":"second","title":"題 second","summary":"概要 second","status":"ACTIVE","stack":"Go","hasDetail":false`) {
		t.Errorf("hasDetail が不正:\n%s", body)
	}
	if strings.Contains(body, "詳細") {
		t.Errorf("一覧に本文が含まれている:\n%s", body)
	}
}

func TestProjectDetail(t *testing.T) {
	f := newFixture(t, nil)
	f.addProject(t, "with-body", 1, true, "## 概要\n\n**太字**")
	f.addProject(t, "no-body", 2, true, "")

	rec := f.do(http.MethodGet, "/api/v1/projects/with-body", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	f.conforms(t, "/api/v1/projects/with-body", rec)
	for _, want := range []string{`"slug":"with-body"`, "\\u003ch2\\u003e", "\\u003cstrong\\u003e"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%q を含むべき:\n%s", want, rec.Body.String())
		}
	}

	rec = f.do(http.MethodGet, "/api/v1/projects/no-body", nil)
	f.conforms(t, "/api/v1/projects/no-body", rec)
	if !strings.Contains(rec.Body.String(), `"html":""`) {
		t.Errorf("本文が無いときは html が空文字:\n%s", rec.Body.String())
	}
}

func TestUnpublishedAndUnknownProjectsAre404(t *testing.T) {
	f := newFixture(t, nil)
	f.addProject(t, "hidden", 1, false, "")

	for _, slug := range []string{"hidden", "nope", "Bad_Slug"} {
		rec := f.do(http.MethodGet, "/api/v1/projects/"+slug, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d", slug, rec.Code)
			continue
		}
		f.conforms(t, "/api/v1/projects/"+slug, rec)
	}
}

func TestProjectsConditionalRequestsAndChange(t *testing.T) {
	f := newFixture(t, nil)
	f.addProject(t, "p", 1, true, "")

	first := f.do(http.MethodGet, "/api/v1/projects", nil)
	etag := first.Header().Get("ETag")
	rec := f.do(http.MethodGet, "/api/v1/projects", map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("status = %d", rec.Code)
	}
	f.conforms(t, "/api/v1/projects", rec)

	// 公開を取り下げると、ETag が変わり、一覧から消える
	if _, err := f.proj.Update(context.Background(), project.Input{
		Slug: "p", Title: "題 p", Summary: "概要 p", Status: "ACTIVE", Order: 1, Published: false,
	}); err != nil {
		t.Fatal(err)
	}
	rec = f.do(http.MethodGet, "/api/v1/projects", map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"slug":"p"`) {
		t.Errorf("取り下げが反映されていない: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestProjectBodyIsSanitized(t *testing.T) {
	f := newFixture(t, nil)
	f.addProject(t, "evil", 1, true, `<script>alert(1)</script> [x](javascript:alert(1))`)
	rec := f.do(http.MethodGet, "/api/v1/projects/evil", nil)
	f.conforms(t, "/api/v1/projects/evil", rec)
	body := strings.ToLower(rec.Body.String())
	for _, bad := range []string{"<script", "\\u003cscript", "javascript:"} {
		if strings.Contains(body, bad) {
			t.Errorf("応答に %q が残っている:\n%s", bad, rec.Body.String())
		}
	}
}

func TestProjectsMethodNotAllowed(t *testing.T) {
	f := newFixture(t, nil)
	for _, p := range []string{"/api/v1/projects", "/api/v1/projects/x"} {
		rec := f.do(http.MethodPost, p, nil)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
			t.Errorf("POST %s: status=%d allow=%q", p, rec.Code, rec.Header().Get("Allow"))
		}
	}
}
