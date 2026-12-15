package markdown_test

import (
	"strings"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/adapter/markdown"
)

func render(t *testing.T, src string) string {
	t.Helper()
	out, err := markdown.Render(src)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestRendersBasicMarkdown(t *testing.T) {
	out := render(t, "## 見出し\n\n本文の**強調**です。\n\n- 項目1\n- 項目2")
	for _, want := range []string{"<h2>見出し</h2>", "<strong>強調</strong>", "<ul>", "<li>項目1</li>"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q を含むべき:\n%s", want, out)
		}
	}
}

func TestRawHTMLIsNotPassedThrough(t *testing.T) {
	cases := map[string]string{
		"script":       "<script>alert(1)</script>",
		"img onerror":  `<img src=x onerror="alert(1)">`,
		"iframe":       `<iframe src="https://evil.example"></iframe>`,
		"インライン":        `文中の<b onclick="x()">太字</b>`,
		"details/svg":  `<svg onload="alert(1)"></svg>`,
		"style":        `<style>body{display:none}</style>`,
	}
	for name, src := range cases {
		out := render(t, src)
		for _, bad := range []string{"<script", "<img", "<iframe", "<svg", "<style", "onerror=", "onclick=", "onload="} {
			if strings.Contains(out, bad) {
				t.Errorf("%s: 出力に %q が残っている:\n%s", name, bad, out)
			}
		}
	}
}

func TestDangerousLinkSchemesAreNeutralized(t *testing.T) {
	for _, src := range []string{
		"[x](javascript:alert(1))",
		"[x](JavaScript:alert(1))",
		"[x](vbscript:msgbox(1))",
		"[x](data:text/html;base64,PHNjcmlwdD4=)",
		"![x](javascript:alert(1))",
	} {
		out := strings.ToLower(render(t, src))
		if strings.Contains(out, "javascript:") || strings.Contains(out, "vbscript:") || strings.Contains(out, "data:text/html") {
			t.Errorf("%q: 危険な URL が残っている:\n%s", src, out)
		}
	}
}

func TestSafeLinksAreKept(t *testing.T) {
	out := render(t, "[GitHub](https://github.com/Alsace-system)")
	if !strings.Contains(out, `<a href="https://github.com/Alsace-system">GitHub</a>`) {
		t.Fatalf("通常のリンクが壊れている:\n%s", out)
	}
}
