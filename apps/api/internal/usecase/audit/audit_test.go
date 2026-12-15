package audit_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"alsace.reeldev.jp/apps/api/internal/usecase/audit"
)

type fakeStore struct {
	entries []audit.Entry
	limit   int
}

func (f *fakeStore) Append(_ context.Context, e audit.Entry) error {
	f.entries = append(f.entries, e)
	return nil
}

func (f *fakeStore) Recent(_ context.Context, limit int) ([]audit.Entry, error) {
	f.limit = limit
	return f.entries, nil
}

func TestRecordValidatesAndStampsUTC(t *testing.T) {
	st := &fakeStore{}
	svc := audit.New(st)
	ctx := context.Background()

	for _, e := range []audit.Entry{{}, {Actor: "admin"}, {Action: "login.success"}} {
		if err := svc.Record(ctx, e); !errors.Is(err, audit.ErrInvalidEntry) {
			t.Errorf("%+v: got %v", e, err)
		}
	}

	if err := svc.Record(ctx, audit.Entry{Actor: "admin", Action: "login.success"}); err != nil {
		t.Fatal(err)
	}
	if len(st.entries) != 1 {
		t.Fatalf("entries = %d", len(st.entries))
	}
	if at := st.entries[0].At; at.IsZero() || at.Location().String() != "UTC" {
		t.Fatalf("At = %v", at)
	}
}

func TestRecordClipsLongFieldsOnRuneBoundary(t *testing.T) {
	st := &fakeStore{}
	svc := audit.New(st)

	// 3 バイト文字を並べて、200 バイト目が文字の途中になるようにする
	long := strings.Repeat("あ", 100)
	if err := svc.Record(context.Background(), audit.Entry{Actor: "admin", Action: "x", Target: long}); err != nil {
		t.Fatal(err)
	}
	got := st.entries[0].Target
	if len(got) > 200 || !utf8.ValidString(got) {
		t.Fatalf("len=%d valid=%v", len(got), utf8.ValidString(got))
	}
}

func TestRecentClampsLimit(t *testing.T) {
	st := &fakeStore{}
	svc := audit.New(st)
	ctx := context.Background()

	_, _ = svc.Recent(ctx, 0)
	if st.limit != 1 {
		t.Fatalf("limit = %d", st.limit)
	}
	_, _ = svc.Recent(ctx, 10_000)
	if st.limit != audit.MaxRecent {
		t.Fatalf("limit = %d", st.limit)
	}
}
