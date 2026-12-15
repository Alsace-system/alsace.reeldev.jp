package admin

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"

	"alsace.reeldev.jp/apps/api/internal/platform/requestid"
	"alsace.reeldev.jp/apps/api/internal/usecase/auth"
	"alsace.reeldev.jp/apps/api/internal/usecase/content"
)

const maxContentFormLen = 64 << 10 // ページ本文の上限(20KB)に余裕を見た値

type textView struct {
	Key, Label, Value, Default, UpdatedAt string
	Customized, Multiline                 bool
	MaxRunes                              int
}

type pageItem struct {
	Slug, Label, Title, UpdatedAt string
	Customized                    bool
}

type editView struct {
	Slug, Label, Title, Body, UpdatedAt string
	Customized, HasPreview              bool
	Preview                             template.HTML
}

// guardPost は、フォーム送信の共通の検査(同一オリジン・本文サイズ・CSRF)。
// 通らなければ応答を書いて false を返す。
func (h *Handler) guardPost(w http.ResponseWriter, r *http.Request, s auth.Session) bool {
	if !sameOrigin(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxContentFormLen)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return false
	}
	if !s.CheckCSRF(r.PostForm.Get("csrf")) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func (h *Handler) serverError(w http.ResponseWriter, r *http.Request, what string, err error) {
	h.deps.Log.ErrorContext(r.Context(), what, "error", err, "request_id", requestid.From(r.Context()))
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

// ---- 文言 ----

func (h *Handler) textsGet(w http.ResponseWriter, r *http.Request, s auth.Session) {
	h.renderTexts(w, r, s, http.StatusOK, r.URL.Query().Get("saved"), "", "")
}

// renderTexts は文言の一覧を描画する。
// savedKey は保存直後の通知用、errKey / errMsg は検証エラーの表示用。
// クエリの値はそのまま表示せず、一覧にあるキーのラベルだけを使う。
func (h *Handler) renderTexts(w http.ResponseWriter, r *http.Request, s auth.Session, status int, savedKey, errKey, errMsg string) {
	texts, err := h.deps.Content.Texts(r.Context())
	if err != nil {
		h.serverError(w, r, "texts", err)
		return
	}
	data := pageData{Title: "文言", Nav: true, CSRF: s.CSRF}
	for _, t := range texts {
		max := t.Def.MaxRunes
		if max == 0 {
			max = 200
		}
		v := textView{
			Key: t.Def.Key, Label: t.Def.Label, Value: t.Value, Default: t.Def.Default,
			Customized: t.Customized, Multiline: t.Def.Multiline, MaxRunes: max,
		}
		data.Texts = append(data.Texts, v)
		if t.Def.Key == savedKey {
			data.Notice = "保存しました: " + t.Def.Label
		}
		if t.Def.Key == errKey && errMsg != "" {
			data.Error = t.Def.Label + ": " + errMsg
		}
	}
	h.render(w, r, status, "texts.html", data)
}

func (h *Handler) textPost(w http.ResponseWriter, r *http.Request, s auth.Session) {
	if !h.guardPost(w, r, s) {
		return
	}
	key := r.PathValue("key")

	var err error
	action := "text.update"
	if r.PostForm.Get("action") == "reset" {
		action = "text.reset"
		err = h.deps.Content.ResetText(r.Context(), key)
	} else {
		err = h.deps.Content.SetText(r.Context(), key, r.PostForm.Get("value"))
	}

	switch {
	case err == nil:
		h.recordTarget(r, "admin", action, "text:"+key) // 値は記録しない
		http.Redirect(w, r, "/admin/texts?saved="+url.QueryEscape(key), http.StatusSeeOther)
	case errors.Is(err, content.ErrUnknownKey):
		http.NotFound(w, r)
	case errors.Is(err, content.ErrInvalidValue):
		h.renderTexts(w, r, s, http.StatusUnprocessableEntity, "", key, content.Message(err))
	default:
		h.serverError(w, r, "text save", err)
	}
}

// ---- ページ ----

func (h *Handler) pagesGet(w http.ResponseWriter, r *http.Request, s auth.Session) {
	pages, err := h.deps.Content.Pages(r.Context())
	if err != nil {
		h.serverError(w, r, "pages", err)
		return
	}
	data := pageData{Title: "ページ", Nav: true, CSRF: s.CSRF}
	for _, p := range pages {
		item := pageItem{Slug: p.Def.Slug, Label: p.Def.Label, Title: p.Title, Customized: p.Customized}
		if p.Customized {
			item.UpdatedAt = p.UpdatedAt.In(jst).Format("2006-01-02 15:04")
		}
		data.PageList = append(data.PageList, item)
	}
	h.render(w, r, http.StatusOK, "pages.html", data)
}

func (h *Handler) renderEdit(w http.ResponseWriter, r *http.Request, s auth.Session, status int,
	p content.Page, title, body string, preview template.HTML, hasPreview bool, notice, errMsg string) {
	ev := &editView{
		Slug: p.Def.Slug, Label: p.Def.Label, Title: title, Body: body,
		Customized: p.Customized, HasPreview: hasPreview, Preview: preview,
	}
	if p.Customized {
		ev.UpdatedAt = p.UpdatedAt.In(jst).Format("2006-01-02 15:04")
	}
	h.render(w, r, status, "page_edit.html", pageData{
		Title: "ページ: " + p.Def.Label, Nav: true, CSRF: s.CSRF, Edit: ev, Notice: notice, Error: errMsg,
	})
}

func (h *Handler) pageGet(w http.ResponseWriter, r *http.Request, s auth.Session) {
	p, err := h.deps.Content.Page(r.Context(), r.PathValue("slug"))
	switch {
	case errors.Is(err, content.ErrUnknownKey):
		http.NotFound(w, r)
		return
	case err != nil:
		h.serverError(w, r, "page", err)
		return
	}
	notice := ""
	switch r.URL.Query().Get("saved") {
	case "1":
		notice = "保存しました"
	case "reset":
		notice = "既定に戻しました"
	}
	h.renderEdit(w, r, s, http.StatusOK, p, p.Title, p.Body, "", false, notice, "")
}

func (h *Handler) pagePost(w http.ResponseWriter, r *http.Request, s auth.Session) {
	if !h.guardPost(w, r, s) {
		return
	}
	slug := r.PathValue("slug")
	p, err := h.deps.Content.Page(r.Context(), slug)
	switch {
	case errors.Is(err, content.ErrUnknownKey):
		http.NotFound(w, r)
		return
	case err != nil:
		h.serverError(w, r, "page", err)
		return
	}
	title, body := r.PostForm.Get("title"), r.PostForm.Get("body")

	switch r.PostForm.Get("action") {
	case "reset":
		if err := h.deps.Content.ResetPage(r.Context(), slug); err != nil {
			h.serverError(w, r, "page reset", err)
			return
		}
		h.recordTarget(r, "admin", "page.reset", "page:"+slug)
		http.Redirect(w, r, "/admin/pages/"+url.PathEscape(slug)+"?saved=reset", http.StatusSeeOther)

	case "preview":
		ct, cb, err := h.deps.Content.ValidatePage(slug, title, body)
		if errors.Is(err, content.ErrInvalidValue) {
			h.renderEdit(w, r, s, http.StatusUnprocessableEntity, p, title, body, "", false, "", content.Message(err))
			return
		} else if err != nil {
			h.serverError(w, r, "page preview", err)
			return
		}
		html, err := h.deps.Render(cb)
		if err != nil {
			h.serverError(w, r, "markdown", err)
			return
		}
		h.renderEdit(w, r, s, http.StatusOK, p, ct, cb, html, true, "", "")

	default: // save
		err := h.deps.Content.SetPage(r.Context(), slug, title, body)
		switch {
		case err == nil:
			h.recordTarget(r, "admin", "page.update", "page:"+slug) // 本文は記録しない
			http.Redirect(w, r, "/admin/pages/"+url.PathEscape(slug)+"?saved=1", http.StatusSeeOther)
		case errors.Is(err, content.ErrInvalidValue):
			// 入力は失わずに、そのまま編集画面に戻す
			h.renderEdit(w, r, s, http.StatusUnprocessableEntity, p, title, body, "", false, "", content.Message(err))
		default:
			h.serverError(w, r, "page save", err)
		}
	}
}
