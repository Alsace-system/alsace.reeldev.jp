package httpadapter_test

import (
	"io"
	"net/http"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/contract"
)

const specPath = "../../../../../api/openapi.yaml"

func loadSpec(t *testing.T) *contract.Spec {
	t.Helper()
	spec, err := contract.Load(specPath)
	if err != nil {
		t.Fatalf("契約を読めません(%s): %v", specPath, err)
	}
	return spec
}

func conforms(t *testing.T, spec *contract.Spec, tmpl string, res *http.Response) {
	t.Helper()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.ValidateResponse(tmpl, "GET", res.StatusCode, res.Header.Get("Content-Type"), body); err != nil {
		t.Errorf("契約違反: %v\n本文: %s", err, body)
	}
}

func TestHealthEndpointsConformToContract(t *testing.T) {
	spec := loadSpec(t)
	srv, hs := newServer(t)

	conforms(t, spec, "/healthz", do(t, http.MethodGet, srv.URL+"/healthz", nil))
	conforms(t, spec, "/readyz", do(t, http.MethodGet, srv.URL+"/readyz", nil))

	hs.Drain() // 終了処理中は 503(契約の Problem)
	res := do(t, http.MethodGet, srv.URL+"/readyz", nil)
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", res.StatusCode)
	}
	conforms(t, spec, "/readyz", res)
}

func TestGenericProblemsConformToProblemSchema(t *testing.T) {
	spec := loadSpec(t)
	srv, _ := newServer(t)

	for name, res := range map[string]*http.Response{
		"404": do(t, http.MethodGet, srv.URL+"/nope", nil),
		"405": do(t, http.MethodPost, srv.URL+"/healthz", nil),
	} {
		body, _ := io.ReadAll(res.Body)
		if err := spec.ValidateSchema("Problem", body); err != nil {
			t.Errorf("%s: Problem に合わない: %v\n%s", name, err, body)
		}
	}
}
