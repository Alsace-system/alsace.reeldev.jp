// Package httpadapter は net/http で usecase を公開する。
// パッケージ名を http にすると net/http と衝突するため httpadapter とする。
package httpadapter

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"alsace.reeldev.jp/apps/api/internal/usecase/health"
)

type statusBody struct {
	Status string `json:"status"`
}

// problem は RFC 9457 の problem details。api/openapi.yaml の Problem と一致させる。
type problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Detail    string `json:"detail,omitempty"`
	Instance  string `json:"instance,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

// Mount は、別のアダプタ(管理画面など)が持つハンドラを、パスを指定して組み込む。
type Mount struct {
	Pattern string
	Handler http.Handler
}

// NewRouter は全エンドポイントとミドルウェアを組み立てて返す。
func NewRouter(hs *health.Service, log *slog.Logger, mounts ...Mount) http.Handler {
	mux := http.NewServeMux()
	for _, m := range mounts {
		mux.Handle(m.Pattern, m.Handler)
	}

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, statusBody{Status: "ok"})
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := hs.Ready(r.Context()); err != nil {
			// 内部の失敗理由はログにだけ出し、レスポンスには含めない。
			log.WarnContext(r.Context(), "not ready",
				"error", err, "request_id", requestIDFrom(r.Context()))
			writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable")
			return
		}
		writeJSON(w, http.StatusOK, statusBody{Status: "ok"})
	})

	// 未定義のパス。定義済みパスへの GET 以外は 405 にする。
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/readyz":
			w.Header().Set("Allow", http.MethodGet)
			writeProblem(w, r, http.StatusMethodNotAllowed, "Method Not Allowed")
		default:
			writeProblem(w, r, http.StatusNotFound, "Not Found")
		}
	})

	// 先頭が最も外側。
	return chain(mux,
		requestID,
		accessLog(log),
		recoverer(log),
		commonHeaders,
	)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, title string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem{
		Type:      "about:blank",
		Title:     title,
		Status:    status,
		Instance:  r.URL.Path,
		RequestID: requestIDFrom(r.Context()),
	})
}
