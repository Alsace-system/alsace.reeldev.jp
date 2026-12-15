// Package markdown は Markdown を HTML に変換する。
//
// 安全性: goldmark の既定設定(WithUnsafe を使わない)に任せる。
//   - Markdown 中の生 HTML は出力されず、コメントに置き換わる
//   - javascript: などの危険な URL スキームのリンクは無効化される
//
// そのため、戻り値を template.HTML として扱ってよい。
// オプションに html.WithUnsafe() を足さないこと(テストで検知する)。
package markdown

import (
	"bytes"
	"html/template"

	"github.com/yuin/goldmark"
)

var md = goldmark.New()

// Render は Markdown を HTML にする。
func Render(src string) (template.HTML, error) {
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil //nolint:gosec // 上記のとおり、生 HTML を通さない設定
}
