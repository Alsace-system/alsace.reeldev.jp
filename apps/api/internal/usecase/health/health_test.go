package health_test

import (
	"context"
	"errors"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/usecase/health"
)

type fakeChecker struct {
	name string
	err  error
}

func (f fakeChecker) Name() string                { return f.name }
func (f fakeChecker) Check(context.Context) error { return f.err }

func TestReady(t *testing.T) {
	boom := errors.New("boom")

	t.Run("チェッカーなしは ready", func(t *testing.T) {
		if err := health.New().Ready(context.Background()); err != nil {
			t.Fatalf("want nil, got %v", err)
		}
	})

	t.Run("全て成功なら ready", func(t *testing.T) {
		s := health.New(fakeChecker{name: "a"}, fakeChecker{name: "b"})
		if err := s.Ready(context.Background()); err != nil {
			t.Fatalf("want nil, got %v", err)
		}
	})

	t.Run("1つでも失敗したらエラー", func(t *testing.T) {
		s := health.New(fakeChecker{name: "a"}, fakeChecker{name: "db", err: boom})
		err := s.Ready(context.Background())
		if !errors.Is(err, boom) {
			t.Fatalf("want boom, got %v", err)
		}
	})

	t.Run("drain 後は常にエラー", func(t *testing.T) {
		s := health.New()
		s.Drain()
		if err := s.Ready(context.Background()); !errors.Is(err, health.ErrDraining) {
			t.Fatalf("want ErrDraining, got %v", err)
		}
	})
}
