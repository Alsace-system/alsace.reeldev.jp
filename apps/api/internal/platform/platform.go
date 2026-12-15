// Package platform は設定・ログ・サーバ起動と停止といった実行基盤を扱う。
// ビジネスロジックは持たない。
package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"
)

// Config は環境変数から読む実行時設定。
type Config struct {
	Addr            string        // ADDR            既定 ":8080"
	DBPath          string        // DB_PATH         既定 "data/alsace.db"(K8s では PVC 上のパス)
	DrainDelay      time.Duration // DRAIN_DELAY     既定 0s(K8s では 5s 程度)
	ShutdownTimeout time.Duration // SHUTDOWN_TIMEOUT 既定 10s
	LogLevel        slog.Level    // LOG_LEVEL       debug|info|warn|error、既定 info
}

// LoadConfig は環境変数から Config を作る。不正な値は起動時にエラーにする。
func LoadConfig() (Config, error) {
	cfg := Config{
		Addr:            envOr("ADDR", ":8080"),
		DBPath:          envOr("DB_PATH", "data/alsace.db"),
		ShutdownTimeout: 10 * time.Second,
	}

	var err error
	if cfg.DrainDelay, err = durationEnv("DRAIN_DELAY", 0); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = durationEnv("SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		return Config{}, err
	}
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return Config{}, fmt.Errorf("LOG_LEVEL: %w", err)
		}
	}
	return cfg, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func durationEnv(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	if d < 0 {
		return 0, fmt.Errorf("%s: 負の値は指定できません", key)
	}
	return d, nil
}

// NewLogger は構造化(JSON)ログを標準出力に出す。
func NewLogger(level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}

// NewServer はタイムアウトと上限を設定した http.Server を返す。
func NewServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}

// Serve はサーバを起動し、ctx が終わったら次の順で止める。
//  1. onDrain を呼ぶ(readiness を 503 にする)
//  2. drain だけ待つ(LB / Service が外すまでの猶予)
//  3. 実行中のリクエストを shutdown 以内に完了させて停止
func Serve(ctx context.Context, srv *http.Server, drain, shutdown time.Duration, onDrain func(), log *slog.Logger) error {
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	select {
	case err := <-errCh: // 起動に失敗した
		return err
	case <-ctx.Done():
	}

	log.Info("draining", "delay", drain.String())
	onDrain()
	select {
	case <-time.After(drain):
	case err := <-errCh:
		return err
	}

	sctx, cancel := context.WithTimeout(context.Background(), shutdown)
	defer cancel()
	log.Info("shutting down", "timeout", shutdown.String())
	if err := srv.Shutdown(sctx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Info("stopped")
	return nil
}
