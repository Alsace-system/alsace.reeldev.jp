// Command alsace-api は alsace.reeldev.jp の API サーバ。
// このファイルは部品の組み立て(DI)だけを行い、ロジックは持たない。
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	httpadapter "alsace.reeldev.jp/apps/api/internal/adapter/http"
	"alsace.reeldev.jp/apps/api/internal/adapter/sqlite"
	"alsace.reeldev.jp/apps/api/internal/platform"
	"alsace.reeldev.jp/apps/api/internal/usecase/health"
)

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// dispatch はサブコマンドを振り分ける。引数なしは serve と同じ。
func dispatch(args []string) error {
	if len(args) == 0 {
		return run()
	}
	switch args[0] {
	case "serve":
		return run()
	case "secrets":
		return runSecrets(args[1:], os.Stdout, os.Stderr)
	case "content-fallback":
		return runContentFallback(args[1:], os.Stdout, os.Stderr)
	default:
		return fmt.Errorf("不明なコマンド %q(serve | secrets | content-fallback)", args[0])
	}
}

func run() error {
	cfg, err := platform.LoadConfig()
	if err != nil {
		return err
	}
	log := platform.NewLogger(cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := sqlite.Open(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	defer db.Close()
	if err := sqlite.Migrate(ctx, db); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	mounts, err := buildAdmin(db, log)
	if err != nil {
		return fmt.Errorf("admin: %w", err)
	}
	pub, err := buildPublic(db, log)
	if err != nil {
		return fmt.Errorf("public api: %w", err)
	}
	mounts = append(mounts, pub...)

	// DB の疎通を readiness に反映する。依存先を増やすときはここに Checker を足す。
	hs := health.New(sqlite.NewChecker(db))
	srv := platform.NewServer(cfg.Addr, httpadapter.NewRouter(hs, log, mounts...))

	log.Info("starting", "addr", cfg.Addr, "db", cfg.DBPath)
	return platform.Serve(ctx, srv, cfg.DrainDelay, cfg.ShutdownTimeout, hs.Drain, log)
}
