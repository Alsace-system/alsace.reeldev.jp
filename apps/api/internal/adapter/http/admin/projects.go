package admin

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"alsace.reeldev.jp/apps/api/internal/usecase/auth"
	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

type statusOption struct{ Value, Label string }

var statusOptions = []statusOption{
	{"ACTIVE", "運用中"},
	{"WIP", "開発中"},
	{"DONE", "完了"},
	{"ARCHIVED", "終了"},
}

type projectRow struct {
	Slug, Title, Status, UpdatedAt string
	Order                          int
	Published                      bool
}

type projectForm struct {
	IsNew                                                 bool
	Slug, Title, Summary, Status, Stack, Body, Order      string
	UpdatedAt                                             string
	Published                                             bool
	Preview                                               template.HTML
	HasPreview                                            bool
}

var errOrderNotNumber = errors.New("order is not a number")

const msgOrderNotNumber = "表示順は、0〜9999 の整数で指定してください"

func formFromProject(p project.Project) projectForm {
	return projectForm{
		Slug: p.Slug, Title: p.Title, Summary: p.Summary, Status: string(p.Status), Stack: p.Stack,
		Body: p.Body, Order: strconv.Itoa(p.Order), Published: p.Published,
		UpdatedAt: p.UpdatedAt.In(jst).Format("2006-01-02 15:04"),
	}
}

// projectInput は、送信されたフォームから入力と、再表示用のフォームを作る。
// 表示順が数字でないときは errOrderNotNumber を返す(フォームは入力のまま返す)。
func projectInput(r *http.Request, slug string, isNew bool) (project.Input, projectForm, error) {
	f := projectForm{
		IsNew: isNew, Slug: slug,
		Title: r.PostForm.Get("title"), Summary: r.PostForm.Get("summary"),
		Status: r.PostForm.Get("status"), Stack: r.PostForm.Get("stack"), Body: r.PostForm.Get("body"),
		Order: strings.TrimSpace(r.PostForm.Get("order")), Published: r.PostForm.Get("published") == "on",
	}
	in := project.Input{
		Slug: slug, Title: f.Title, Summary: f.Summary, Status: f.Status,
		Stack: f.Stack, Body: f.Body, Published: f.Published,
	}
	n, err := strconv.Atoi(f.Order)
	if err != nil {
		return in, f, errOrderNotNumber
	}
	in.Order = n
	return in, f, nil
}

func (h *Handler) renderProjectForm(w http.ResponseWriter, r *http.Request, s auth.Session, status int, f projectForm, notice, errMsg string) {
	title := "プロジェクト: " + f.Slug
	if f.IsNew {
		title = "プロジェクトの新規作成"
	}
	h.render(w, r, status, "project_edit.html", pageData{
		Title: title, Nav: true, CSRF: s.CSRF, ProjForm: &f, Statuses: statusOptions,
		Notice: notice, Error: errMsg,
	})
}

func (h *Handler) projectsGet(w http.ResponseWriter, r *http.Request, s auth.Session) {
	list, err := h.deps.Projects.List(r.Context())
	if err != nil {
		h.serverError(w, r, "projects", err)
		return
	}
	data := pageData{Title: "プロジェクト", Nav: true, CSRF: s.CSRF}
	if r.URL.Query().Get("deleted") == "1" {
		data.Notice = "削除しました"
	}
	for _, p := range list {
		data.Projects = append(data.Projects, projectRow{
			Slug: p.Slug, Title: p.Title, Status: string(p.Status), Order: p.Order, Published: p.Published,
			UpdatedAt: p.UpdatedAt.In(jst).Format("2006-01-02 15:04"),
		})
	}
	h.render(w, r, http.StatusOK, "projects.html", data)
}

func (h *Handler) projectNewGet(w http.ResponseWriter, r *http.Request, s auth.Session) {
	h.renderProjectForm(w, r, s, http.StatusOK,
		projectForm{IsNew: true, Status: "WIP", Order: strconv.Itoa(project.DefaultOrder)}, "", "")
}

func (h *Handler) projectCreate(w http.ResponseWriter, r *http.Request, s auth.Session) {
	if !h.guardPost(w, r, s) {
		return
	}
	slug := strings.TrimSpace(r.PostForm.Get("slug"))
	in, f, oerr := projectInput(r, slug, true)
	if oerr != nil {
		h.renderProjectForm(w, r, s, http.StatusUnprocessableEntity, f, "", msgOrderNotNumber)
		return
	}

	p, err := h.deps.Projects.Create(r.Context(), in)
	if err != nil {
		if msg := project.Message(err); msg != "" {
			h.renderProjectForm(w, r, s, http.StatusUnprocessableEntity, f, "", msg)
			return
		}
		h.serverError(w, r, "project create", err)
		return
	}
	h.recordTarget(r, "admin", "project.create", "project:"+p.Slug) // 内容は記録しない
	http.Redirect(w, r, "/admin/projects/"+url.PathEscape(p.Slug)+"?saved=1", http.StatusSeeOther)
}

func (h *Handler) projectGet(w http.ResponseWriter, r *http.Request, s auth.Session) {
	p, err := h.deps.Projects.Get(r.Context(), r.PathValue("slug"))
	if errors.Is(err, project.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.serverError(w, r, "project", err)
		return
	}
	notice := ""
	if r.URL.Query().Get("saved") == "1" {
		notice = "保存しました"
	}
	h.renderProjectForm(w, r, s, http.StatusOK, formFromProject(p), notice, "")
}

func (h *Handler) projectPost(w http.ResponseWriter, r *http.Request, s auth.Session) {
	if !h.guardPost(w, r, s) {
		return
	}
	slug := r.PathValue("slug")
	existing, err := h.deps.Projects.Get(r.Context(), slug)
	if errors.Is(err, project.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.serverError(w, r, "project", err)
		return
	}

	switch r.PostForm.Get("action") {
	case "delete":
		// 誤操作を避けるため、確認のチェックが無ければ削除しない
		if r.PostForm.Get("confirm") != "yes" {
			h.renderProjectForm(w, r, s, http.StatusUnprocessableEntity, formFromProject(existing), "",
				"削除するには、確認のチェックを入れてください")
			return
		}
		if err := h.deps.Projects.Delete(r.Context(), slug); err != nil && !errors.Is(err, project.ErrNotFound) {
			h.serverError(w, r, "project delete", err)
			return
		}
		h.recordTarget(r, "admin", "project.delete", "project:"+slug)
		http.Redirect(w, r, "/admin/projects?deleted=1", http.StatusSeeOther)

	case "preview":
		in, f, oerr := projectInput(r, slug, false)
		if oerr != nil {
			h.renderProjectForm(w, r, s, http.StatusUnprocessableEntity, f, "", msgOrderNotNumber)
			return
		}
		p, err := h.deps.Projects.Validate(in)
		if err != nil {
			if msg := project.Message(err); msg != "" {
				h.renderProjectForm(w, r, s, http.StatusUnprocessableEntity, f, "", msg)
				return
			}
			h.serverError(w, r, "project preview", err)
			return
		}
		if p.Body != "" {
			html, err := h.deps.Render(p.Body)
			if err != nil {
				h.serverError(w, r, "markdown", err)
				return
			}
			f.Preview = html
		}
		f.HasPreview = true
		f.UpdatedAt = formFromProject(existing).UpdatedAt
		h.renderProjectForm(w, r, s, http.StatusOK, f, "", "")

	default: // save
		in, f, oerr := projectInput(r, slug, false)
		f.UpdatedAt = formFromProject(existing).UpdatedAt
		if oerr != nil {
			h.renderProjectForm(w, r, s, http.StatusUnprocessableEntity, f, "", msgOrderNotNumber)
			return
		}
		if _, err := h.deps.Projects.Update(r.Context(), in); err != nil {
			if msg := project.Message(err); msg != "" {
				h.renderProjectForm(w, r, s, http.StatusUnprocessableEntity, f, "", msg)
				return
			}
			h.serverError(w, r, "project update", err)
			return
		}
		h.recordTarget(r, "admin", "project.update", "project:"+slug)
		http.Redirect(w, r, "/admin/projects/"+url.PathEscape(slug)+"?saved=1", http.StatusSeeOther)
	}
}
