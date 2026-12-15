package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"alsace.reeldev.jp/apps/api/internal/adapter/markdown"
	"alsace.reeldev.jp/apps/api/internal/usecase/content"
)

// web(SSR)は、api に一度も繋がらないときのために、既定の文言とページを手元に持つ。
// 内容の正本は usecase/content/registry.go で、web 側のファイルはここから生成する。
// 手で編集せず、registry.go を変えたら再生成すること(fallback_test.go が差分を検出する)。

type fallbackPage struct {
	Title string `json:"title"`
	HTML  string `json:"html"`
}

type fallbackFile struct {
	Texts map[string]string       `json:"texts"`
	Pages map[string]fallbackPage `json:"pages"`
}

// buildFallback は、既定の文言とページ(Markdown は HTML に変換済み)を JSON にする。
// ページの HTML は、api が編集前に返すものと同じ変換結果になる。
func buildFallback() ([]byte, error) {
	f := fallbackFile{Texts: map[string]string{}, Pages: map[string]fallbackPage{}}
	for _, d := range content.DefaultTexts() {
		f.Texts[d.Key] = d.Default
	}
	for _, p := range content.DefaultPages() {
		html, err := markdown.Render(p.DefaultBody)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Slug, err)
		}
		f.Pages[p.Slug] = fallbackPage{Title: p.DefaultTitle, HTML: string(html)}
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf) // キーは辞書順で出るので、出力は毎回同じになる
	enc.SetEscapeHTML(false)     // HTML を \u003c と書かず、読めるまま出す
	enc.SetIndent("", "  ")
	if err := enc.Encode(f); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func runContentFallback(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("content-fallback", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "", "出力先のファイル(省略時は標準出力)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("余分な引数があります")
	}

	b, err := buildFallback()
	if err != nil {
		return err
	}
	if *out == "" {
		_, err = stdout.Write(b)
		return err
	}
	// ファイルへは Go が直接 UTF-8 で書く(PowerShell の > は UTF-16 になることがあるため)
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Fprintln(stderr, "書き出しました:", *out)
	return nil
}
