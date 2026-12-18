package content

// DefaultTexts は、編集できる文言の一覧。新しい文言を足すときは、ここに 1 行足す。
// Default は、保存が無いときに使われる文面。公式サイトに出るので、事実だけを書くこと
// (仮の文面・演出的な言い回し・内部向けの表示は入れない)。
func DefaultTexts() []TextDef {
	return []TextDef{
		{
			Key: "home.lead", Label: "表紙: リード文", MaxRunes: 200,
			Default: "Kubernetes などのインフラ開発を行っています。",
		},
		{
			Key: "home.news_heading", Label: "表紙: 見出し(お知らせ)", MaxRunes: 40,
			Default: "お知らせ",
		},
		{
			Key: "home.projects_heading", Label: "表紙: 見出し(プロジェクト)", MaxRunes: 40,
			Default: "プロジェクト",
		},
		{
			Key: "projects.lead", Label: "プロジェクト一覧: リード文", MaxRunes: 200,
			Default: "これまでに作ったもの、いま作っているもの。",
		},
	}
}

// DefaultPages は、編集できるページの一覧。本文は Markdown。
func DefaultPages() []PageDef {
	return []PageDef{
		{
			Slug: "about", Label: "About", DefaultTitle: "About",
			DefaultBody: `Alsace-system は、Kubernetes などのインフラ開発を行っています。

開発には Node.js と Go を使っています。`,
		},
	}
}
