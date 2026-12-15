// Package health は liveness / readiness の判定ロジックを持つ。
// 依存先(DB など)は Checker として外から渡され、このパッケージは実装を知らない。
package health

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
)

// ErrDraining は終了処理中で、新規リクエストを受けたくない状態を表す。
var ErrDraining = errors.New("draining")

// Checker は readiness に関わる依存先 1 つの状態確認。
type Checker interface {
	Name() string
	Check(ctx context.Context) error
}

// Service は readiness を判定する。
type Service struct {
	checkers []Checker
	draining atomic.Bool
}

// New は Service を作る。Checker は 0 個でもよい。
func New(checkers ...Checker) *Service {
	return &Service{checkers: checkers}
}

// Drain は終了処理に入ったことを記録する。以降 Ready は常にエラーを返す。
// Kubernetes が Pod をエンドポイントから外す猶予を作るために使う。
func (s *Service) Drain() {
	s.draining.Store(true)
}

// Ready は受付可能なら nil を返す。失敗した Checker はすべてまとめて返す。
func (s *Service) Ready(ctx context.Context) error {
	if s.draining.Load() {
		return ErrDraining
	}
	var errs []error
	for _, c := range s.checkers {
		if err := c.Check(ctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Name(), err))
		}
	}
	return errors.Join(errs...)
}
