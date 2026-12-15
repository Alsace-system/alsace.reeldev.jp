// Package admin は /admin 配下の管理画面(HTML)を提供する。
// 描画は html/template、画面と CSS はバイナリに embed する。
package admin

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"alsace.reeldev.jp/apps/api/internal/platform/requestid"
	"alsace.reeldev.jp/apps/api/internal/usecase/audit"
	"alsace.reeldev.jp/apps/api/internal/usecase/auth"
	"alsace.reeldev.jp/apps/api/internal/usecase/content"
	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/admin.css
var staticFS embed.FS

var jst = time.FixedZone("JST", 9*60*60)

// Deps は管理画面が使う usecase。
type Deps struct {
	Auth     *auth.Authenticator
	Sessions *auth.Sessions
	Audit    *audit.Service
	Content  *content.Service
	Projects *project.Service
	// Render は Markdown を HTML にする。生 HTML を通さない実装を渡すこと(adapter/markdown)。
	Render func(string) (template.HTML, error)
	Log    *slog.Logger
}

// Config は管理画面の動作設定。
type Config struct {
	CookieSecure     bool
	TrustedProxyHops int
}

// Handler は /admin/ 配下を処理する。
type Handler struct {
	deps       Deps
	cfg        Config
	tmpl       *template.Template
	css        []byte
	cookieName string
	now        func() time.Time
	mux        *http.ServeMux
}

func New(d Deps, cfg Config) (*Handler, error) {
	if d.Auth == nil || d.Sessions == nil || d.Audit == nil || d.Content == nil || d.Projects == nil || d.Render == nil || d.Log == nil {
		return nil, errors.New("admin: 依存が不足しています")
	}
	tmpl, err := template.ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	css, err := staticFS.ReadFile("static/admin.css")
	if err != nil {
		return nil, err
	}

	h := &Handler{deps: d, cfg: cfg, tmpl: tmpl, css: css, now: time.Now}
	// __Secure- 接頭辞は、Secure 付きでしか受け付けられない Cookie であることをブラウザに強制させる。
	// (__Host- は Path=/ が必須で、Path=/admin に絞れないため使わない)
	h.cookieName = "alsace_admin"
	if cfg.CookieSecure {
		h.cookieName = "__Secure-alsace_admin"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/{$}", h.authed(h.dashboard))
	mux.HandleFunc("GET /admin/login", h.loginGet)
	mux.HandleFunc("POST /admin/login", h.loginPost)
	mux.HandleFunc("POST /admin/logout", h.authed(h.logout))
	mux.HandleFunc("GET /admin/texts", h.authed(h.textsGet))
	mux.HandleFunc("POST /admin/texts/{key}", h.authed(h.textPost))
	mux.HandleFunc("GET /admin/pages", h.authed(h.pagesGet))
	mux.HandleFunc("GET /admin/pages/{slug}", h.authed(h.pageGet))
	mux.HandleFunc("POST /admin/pages/{slug}", h.authed(h.pagePost))
	mux.HandleFunc("GET /admin/projects", h.authed(h.projectsGet))
	mux.HandleFunc("GET /admin/projects/new", h.authed(h.projectNewGet))
	mux.HandleFunc("POST /admin/projects", h.authed(h.projectCreate))
	mux.HandleFunc("GET /admin/projects/{slug}", h.authed(h.projectGet))
	mux.HandleFunc("POST /admin/projects/{slug}", h.authed(h.projectPost))
	mux.HandleFunc("GET /admin/static/admin.css", h.stylesheet)
	mux.HandleFunc("/admin/", http.NotFound)
	h.mux = mux
	return h, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	hd := w.Header()
	hd.Set("Content-Security-Policy",
		"default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	hd.Set("X-Frame-Options", "DENY")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	hd.Set("Cache-Control", "no-store")
	h.mux.ServeHTTP(w, r)
}

// ---- セッション ----

func (h *Handler) session(r *http.Request) (auth.Session, bool) {
	c, err := r.Cookie(h.cookieName)
	if err != nil {
		return auth.Session{}, false
	}
	s, err := h.deps.Sessions.Parse(c.Value, h.now())
	return s, err == nil
}

func (h *Handler) setCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookieName,
		Value:    token,
		Path:     "/admin",
		HttpOnly: true,
		Secure:   h.cfg.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookieName,
		Value:    "",
		Path:     "/admin",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cfg.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

// authed はログイン済みのときだけ next を呼ぶ。操作があれば無操作期限を延ばす。
func (h *Handler) authed(next func(http.ResponseWriter, *http.Request, auth.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := h.session(r)
		if !ok {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		if now := h.now(); now.Sub(s.LastSeen) >= auth.RefreshAfter {
			if tok, ns, err := h.deps.Sessions.Refresh(s, now); err == nil {
				h.setCookie(w, tok)
				s = ns
			}
		}
		next(w, r, s)
	}
}

// ---- 画面 ----

type entryView struct {
	At, Actor, Action, Target, IP string
}

type pageData struct {
	Title     string
	Error     string
	Notice    string
	Nav       bool
	CSRF      string
	ExpiresAt string
	// TOTPEnabled は二段階認証が有効か。ログイン画面のコード欄と、
	// ダッシュボードの未導入案内の出し分けに使う。
	TOTPEnabled bool
	Entries     []entryView
	Texts       []textView
	PageList    []pageItem
	Edit        *editView
	Projects    []projectRow
	ProjForm    *projectForm
	Statuses    []statusOption
}

func (h *Handler) render(w http.ResponseWriter, r *http.Request, status int, name string, data pageData) {
	// 先にバッファへ描画し、失敗したときに途中までの HTML を送らない。
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "template", "name", name, "error", err,
			"request_id", requestid.From(r.Context()))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (h *Handler) stylesheet(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	_, _ = w.Write(h.css)
}

func (h *Handler) loginGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.session(r); ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	h.render(w, r, http.StatusOK, "login.html", h.loginData(""))
}

// loginData はログイン画面用。TOTP 未導入ならコード欄を出さない。
func (h *Handler) loginData(errMsg string) pageData {
	return pageData{Title: "ログイン", Error: errMsg, TOTPEnabled: h.deps.Auth.TOTPEnabled()}
}

const (
	msgLoginFailed  = "ログインできませんでした。入力内容を確認してください。"
	msgRateLimited  = "失敗が続いたため、しばらく受け付けられません。時間をおいてやり直してください。"
	maxLoginFormLen = 4 << 10
)

func (h *Handler) loginPost(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginFormLen)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	ip := ClientIP(r, h.cfg.TrustedProxyHops)
	err := h.deps.Auth.Login(ip, r.PostForm.Get("password"), r.PostForm.Get("code"))

	switch {
	case err == nil:
		tok, _, ierr := h.deps.Sessions.Issue(h.now())
		if ierr != nil {
			h.deps.Log.ErrorContext(r.Context(), "issue session", "error", ierr)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		h.record(r, "admin", "login.success")
		h.setCookie(w, tok)
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)

	case errors.Is(err, auth.ErrRateLimited):
		h.record(r, "anonymous", "login.ratelimited")
		h.render(w, r, http.StatusTooManyRequests, "login.html", h.loginData(msgRateLimited))

	default:
		h.record(r, "anonymous", "login.failure")
		h.deps.Log.WarnContext(r.Context(), "login failed", "ip", ip,
			"request_id", requestid.From(r.Context()))
		h.render(w, r, http.StatusUnauthorized, "login.html", h.loginData(msgLoginFailed))
	}
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request, s auth.Session) {
	if !sameOrigin(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginFormLen)
	if err := r.ParseForm(); err != nil || !s.CheckCSRF(r.PostForm.Get("csrf")) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	h.record(r, "admin", "logout")
	h.clearCookie(w)
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request, s auth.Session) {
	recent, err := h.deps.Audit.Recent(r.Context(), 20)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "audit recent", "error", err,
			"request_id", requestid.From(r.Context()))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	entries := make([]entryView, 0, len(recent))
	for _, e := range recent {
		entries = append(entries, entryView{
			At:     e.At.In(jst).Format("2006-01-02 15:04:05"),
			Actor:  e.Actor,
			Action: e.Action,
			Target: e.Target,
			IP:     e.RemoteIP,
		})
	}

	// 期限は、絶対期限と無操作期限の早いほう。
	exp := s.IssuedAt.Add(auth.AbsoluteTTL)
	if idle := s.LastSeen.Add(auth.IdleTTL); idle.Before(exp) {
		exp = idle
	}
	h.render(w, r, http.StatusOK, "dashboard.html", pageData{
		Title:       "ダッシュボード",
		Nav:         true,
		CSRF:        s.CSRF,
		ExpiresAt:   exp.In(jst).Format("15:04"),
		TOTPEnabled: h.deps.Auth.TOTPEnabled(),
		Entries:     entries,
	})
}

// record は監査ログを残す。失敗しても操作自体は止めず、ログに残す。
func (h *Handler) record(r *http.Request, actor, action string) {
	h.recordTarget(r, actor, action, "")
}

// recordTarget は target 付きで監査ログを残す。target には識別子だけを入れ、値や本文は入れない。
func (h *Handler) recordTarget(r *http.Request, actor, action, target string) {
	err := h.deps.Audit.Record(r.Context(), audit.Entry{
		Actor:     actor,
		Action:    action,
		Target:    target,
		RemoteIP:  ClientIP(r, h.cfg.TrustedProxyHops),
		RequestID: requestid.From(r.Context()),
	})
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "audit failed", "action", action, "error", err)
	}
}
