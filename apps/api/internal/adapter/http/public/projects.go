package public

import (
	"errors"
	"net/http"
	"time"

	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

// 応答の形(api/openapi.yaml の ProjectSummary / ProjectList / ProjectDetail と一致させる)。

type projectItem struct {
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
	Status    string `json:"status"`
	Stack     string `json:"stack"`
	HasDetail bool   `json:"hasDetail"`
}

type projectsBody struct {
	Projects []projectItem `json:"projects"`
}

type projectDetailBody struct {
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Summary   string    `json:"summary"`
	Status    string    `json:"status"`
	Stack     string    `json:"stack"`
	HTML      string    `json:"html"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (h *Handler) projects(w http.ResponseWriter, r *http.Request) {
	list, err := h.deps.Projects.ListPublished(r.Context())
	if err != nil {
		h.fail(w, r, "projects", err)
		return
	}
	body := projectsBody{Projects: make([]projectItem, 0, len(list))} // 空でも null ではなく [] にする
	for _, p := range list {
		body.Projects = append(body.Projects, projectItem{
			Slug: p.Slug, Title: p.Title, Summary: p.Summary,
			Status: string(p.Status), Stack: p.Stack, HasDetail: p.Body != "",
		})
	}
	h.respond(w, r, body)
}

func (h *Handler) project(w http.ResponseWriter, r *http.Request) {
	p, err := h.deps.Projects.GetPublished(r.Context(), r.PathValue("slug"))
	if errors.Is(err, project.ErrNotFound) {
		h.problem(w, r, http.StatusNotFound, "Not Found")
		return
	}
	if err != nil {
		h.fail(w, r, "project", err)
		return
	}

	html := ""
	if p.Body != "" {
		out, err := h.deps.Render(p.Body)
		if err != nil {
			h.fail(w, r, "markdown", err)
			return
		}
		html = string(out)
	}
	h.respond(w, r, projectDetailBody{
		Slug: p.Slug, Title: p.Title, Summary: p.Summary, Status: string(p.Status),
		Stack: p.Stack, HTML: html, UpdatedAt: p.UpdatedAt.UTC(),
	})
}
