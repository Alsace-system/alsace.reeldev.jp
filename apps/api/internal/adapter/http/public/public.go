// Package public は、認証なしで読める公開 API(/api/v1/...)を提供する。
// 応答の形は api/openapi.yaml が正本で、契約テストで検証する。
package public

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"alsace.reeldev.jp/apps/api/internal/platform/requestid"
	"alsace.reeldev.jp/apps/api/internal/usecase/content"
	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

// 管理画面での編集を、少し遅れて反映してよい(web 側もキャッシュする)。
const cacheControl = "public, max-age=30"

// Deps は公開 API が使う依存。
type Deps struct {
	Content  *content.Service
	Projects *project.Service
	// Render は Markdown を HTML にする。生 HTML を通さない実装を渡すこと(adapter/markdown)。
	Render func(string) (template.HTML, error)
	Log    *slog.Logger
}

type Handler struct {
	deps Deps
	mux  *http.ServeMux
}

func New(d Deps) (*Handler, error) {
	if d.Content == nil || d.Projects == nil || d.Render == nil || d.Log == nil {
		return nil, errors.New("public: 依存が不足しています")
	}
	h := &Handler{deps: d}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/site-texts", h.siteTexts)
	mux.HandleFunc("GET /api/v1/pages/{slug}", h.page)
	mux.HandleFunc("GET /api/v1/projects", h.projects)
	mux.HandleFunc("GET /api/v1/projects/{slug}", h.project)
	mux.HandleFunc("/api/", h.fallback)
	h.mux = mux
	return h, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// ---- 応答の形(api/openapi.yaml の SiteTexts / Page と一致させる)----

type siteTextsBody struct {
	Texts map[string]string `json:"texts"`
}

type pageBody struct {
	Slug      string     `json:"slug"`
	Title     string     `json:"title"`
	HTML      string     `json:"html"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

// ---- ハンドラ ----

func (h *Handler) siteTexts(w http.ResponseWriter, r *http.Request) {
	texts, err := h.deps.Content.Texts(r.Context())
	if err != nil {
		h.fail(w, r, "site-texts", err)
		return
	}
	body := siteTextsBody{Texts: make(map[string]string, len(texts))}
	for _, t := range texts {
		body.Texts[t.Def.Key] = t.Value
	}
	h.respond(w, r, body)
}

func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	p, err := h.deps.Content.Page(r.Context(), r.PathValue("slug"))
	if errors.Is(err, content.ErrUnknownKey) {
		h.problem(w, r, http.StatusNotFound, "Not Found")
		return
	}
	if err != nil {
		h.fail(w, r, "page", err)
		return
	}
	html, err := h.deps.Render(p.Body)
	if err != nil {
		h.fail(w, r, "markdown", err)
		return
	}
	body := pageBody{Slug: p.Def.Slug, Title: p.Title, HTML: string(html)}
	if p.Customized {
		t := p.UpdatedAt.UTC()
		body.UpdatedAt = &t
	}
	h.respond(w, r, body)
}

func (h *Handler) fallback(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/api/v1/site-texts" || p == "/api/v1/projects" ||
		strings.HasPrefix(p, "/api/v1/pages/") || strings.HasPrefix(p, "/api/v1/projects/") {
		w.Header().Set("Allow", http.MethodGet)
		h.problem(w, r, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	h.problem(w, r, http.StatusNotFound, "Not Found")
}

// ---- 応答の書き出し ----

// respond は 200 の JSON を返す。ETag を付け、If-None-Match が一致すれば 304 にする。
func (h *Handler) respond(w http.ResponseWriter, r *http.Request, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		h.fail(w, r, "marshal", err)
		return
	}
	sum := sha256.Sum256(b)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`

	hd := w.Header()
	hd.Set("ETag", etag)
	hd.Set("Cache-Control", cacheControl)
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	hd.Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

// etagMatches は If-None-Match(カンマ区切り、* 、弱い検証子 W/ を含みうる)が etag に一致するか。
func etagMatches(header, etag string) bool {
	for _, c := range strings.Split(header, ",") {
		c = strings.TrimSpace(c)
		if c == "*" || strings.TrimPrefix(c, "W/") == etag {
			return true
		}
	}
	return false
}

type problemBody struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Instance  string `json:"instance,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

func (h *Handler) problem(w http.ResponseWriter, r *http.Request, status int, title string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problemBody{
		Type: "about:blank", Title: title, Status: status,
		Instance: r.URL.Path, RequestID: requestid.From(r.Context()),
	})
}

// fail は内部エラーをログに残し、詳細を含まない 500 を返す。
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	h.deps.Log.ErrorContext(r.Context(), what, "error", err, "request_id", requestid.From(r.Context()))
	h.problem(w, r, http.StatusInternalServerError, "Internal Server Error")
}
