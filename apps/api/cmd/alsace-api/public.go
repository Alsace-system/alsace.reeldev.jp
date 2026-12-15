package main

import (
	"database/sql"
	"log/slog"

	httpadapter "alsace.reeldev.jp/apps/api/internal/adapter/http"
	"alsace.reeldev.jp/apps/api/internal/adapter/http/public"
	"alsace.reeldev.jp/apps/api/internal/adapter/markdown"
	"alsace.reeldev.jp/apps/api/internal/adapter/sqlite"
	"alsace.reeldev.jp/apps/api/internal/usecase/content"
	"alsace.reeldev.jp/apps/api/internal/usecase/project"
)

// buildPublic は公開の読み取り API(/api/)を組み立てる。認証なしで読める内容だけを返す。
func buildPublic(db *sql.DB, log *slog.Logger) ([]httpadapter.Mount, error) {
	h, err := public.New(public.Deps{
		Content:  content.New(sqlite.NewContentStore(db), content.DefaultTexts(), content.DefaultPages()),
		Projects: project.New(sqlite.NewProjectStore(db)),
		Render:   markdown.Render,
		Log:      log,
	})
	if err != nil {
		return nil, err
	}
	return []httpadapter.Mount{{Pattern: "/api/", Handler: h}}, nil
}
