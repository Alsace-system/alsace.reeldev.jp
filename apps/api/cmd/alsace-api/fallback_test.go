package main

import (
	"bytes"
	"os"
	"testing"
)

const fallbackPath = "../../../web/src/lib/api/fallback.json"

// web のフォールバック(既定値のコピー)が、registry.go とずれていないことを確認する。
// 失敗したら、次のコマンドで再生成する(apps/api で実行):
//
//	go run ./cmd/alsace-api content-fallback -o ../web/src/lib/api/fallback.json
func TestWebFallbackIsUpToDate(t *testing.T) {
	want, err := buildFallback()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(fallbackPath)
	if err != nil {
		t.Fatalf("web のフォールバックを読めません: %v\n生成してください: go run ./cmd/alsace-api content-fallback -o ../web/src/lib/api/fallback.json", err)
	}
	// Git の改行変換(CRLF)の影響は無視する
	got = bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(got, want) {
		t.Fatalf("web のフォールバックが registry.go と一致しません。再生成してください:\n  go run ./cmd/alsace-api content-fallback -o ../web/src/lib/api/fallback.json")
	}
}

func TestBuildFallbackContainsEveryDefault(t *testing.T) {
	b, err := buildFallback()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"home.lead"`, `"about"`, "<p>"} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("%s を含むべき:\n%s", want, b)
		}
	}
	if bytes.Contains(b, []byte(`\u003c`)) {
		t.Error("HTML がエスケープされている(SetEscapeHTML(false) のはず)")
	}
}
