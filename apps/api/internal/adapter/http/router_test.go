package httpadapter_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	httpadapter "alsace.reeldev.jp/apps/api/internal/adapter/http"
	"alsace.reeldev.jp/apps/api/internal/usecase/health"
)

func newServer(t *testing.T) (*httptest.Server, *health.Service) {
	t.Helper()
	hs := health.New()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(httpadapter.NewRouter(hs, log))
	t.Cleanup(srv.Close)
	return srv, hs
}

func do(t *testing.T, method, url string, hdr map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestHealthz(t *testing.T) {
	srv, _ := newServer(t)
	res := do(t, http.MethodGet, srv.URL+"/healthz", nil)

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q", ct)
	}
	var body map[string]string
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Fatalf("body = %v", body)
	}
}

func TestReadyz(t *testing.T) {
	srv, hs := newServer(t)

	if res := do(t, http.MethodGet, srv.URL+"/readyz", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("before drain: status = %d", res.StatusCode)
	}

	hs.Drain()
	res := do(t, http.MethodGet, srv.URL+"/readyz", nil)
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("after drain: status = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
	var p map[string]any
	if err := json.NewDecoder(res.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p["status"] != float64(503) || p["title"] == "" {
		t.Fatalf("problem = %v", p)
	}
	if _, leaked := p["detail"]; leaked {
		t.Fatalf("内部の理由がレスポンスに漏れている: %v", p)
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	srv, _ := newServer(t)

	res := do(t, http.MethodGet, srv.URL+"/nope", nil)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("404 expected, got %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}

	res = do(t, http.MethodPost, srv.URL+"/healthz", nil)
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("405 expected, got %d", res.StatusCode)
	}
	if res.Header.Get("Allow") != "GET" {
		t.Fatalf("Allow = %q", res.Header.Get("Allow"))
	}
}

func TestRequestID(t *testing.T) {
	srv, _ := newServer(t)

	t.Run("正しい値は引き継ぐ", func(t *testing.T) {
		res := do(t, http.MethodGet, srv.URL+"/healthz", map[string]string{"X-Request-Id": "abc-123"})
		if got := res.Header.Get("X-Request-Id"); got != "abc-123" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("無ければ発行する", func(t *testing.T) {
		res := do(t, http.MethodGet, srv.URL+"/healthz", nil)
		if got := res.Header.Get("X-Request-Id"); len(got) != 32 {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("不正な値は捨てて発行し直す", func(t *testing.T) {
		bad := strings.Repeat("x", 65)
		res := do(t, http.MethodGet, srv.URL+"/healthz", map[string]string{"X-Request-Id": bad})
		if got := res.Header.Get("X-Request-Id"); got == bad || len(got) != 32 {
			t.Fatalf("got %q", got)
		}
	})
}
