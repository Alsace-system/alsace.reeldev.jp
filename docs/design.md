# Alsace-system サイト設計書

- 対象: https://alsace.reeldev.jp
- ステータス: Draft v2(Phase 1 範囲で合意済み。連絡窓口は設けない)
- 組織: Alsace-system(Kubernetes 等のインフラ開発)
- 技術スタック: Node.js(Astro / TypeScript)+ Go

## 1. コンセプト

「開発者の作業ノートがそのまま公開されている」サイト。
1ページ = 1枚のノート用紙。ナビゲーション = 付箋タブ。更新情報 = 日付付きメモ。

## 2. 設計原則

1. **静的ファースト**: 記事・プロジェクト紹介はビルド時に静的生成。APIが落ちても閲覧は止まらない
2. **契約ファースト**: フロントとAPIの境界は OpenAPI(`api/openapi.yaml`)が正本。型はそこから生成
3. **依存方向の固定**: Go は `domain ← usecase ← adapter`。CIで違反を検出
4. **拡張は追加で行う**: 新機能は新ディレクトリの追加で済ませ、既存コードの書き換えを最小化
5. **判断は記録する**: 迷った設計判断は `docs/adr/` に1枚書く

## 3. 役割分担

| 層 | 技術 | 責務 |
|---|---|---|
| `apps/web` | Node.js + Astro (TS) | ノートテーマUI、Markdown記事、静的出力 |
| `apps/api` | Go(標準 `net/http`) | ヘルスチェック(Phase 1)。以降のAPIは拡張で追加 |
| `api/` | OpenAPI 3.1 | 唯一の契約。TS型とGoサーバI/Fを生成 |
| `deploy/` | Kustomize + Dockerfile | 自社K8sで運用 |

## 4. ディレクトリ構成

```
alsace.reeldev.jp/
├─ apps/
│  ├─ web/                        # Node.js / Astro
│  │  ├─ src/
│  │  │  ├─ layouts/Notebook.astro
│  │  │  ├─ components/           # Tape, Sticky, Stamp, NavTabs ...
│  │  │  ├─ content/              # notes/ projects/ (Markdown)
│  │  │  ├─ pages/
│  │  │  ├─ styles/               # tokens.css, paper.css, components.css
│  │  │  └─ lib/api/              # 生成クライアント(手編集禁止)
│  │  ├─ public/
│  │  └─ astro.config.mjs
│  └─ api/                        # Go
│     ├─ cmd/alsace-api/main.go   # 組み立てのみ(DI)
│     ├─ internal/
│     │  ├─ domain/               # 外部依存ゼロ
│     │  ├─ usecase/              # ロジック + ports(interface)
│     │  ├─ adapter/
│     │  │  ├─ http/              # ハンドラ、ミドルウェア、生成コード
│     │  │  └─ memory/            # 初期保存実装(後でDBに差替)
│     │  └─ platform/             # config, logger, graceful shutdown
│     └─ go.mod
├─ api/
│  ├─ openapi.yaml                # 契約の正本
│  └─ oapi-codegen.yaml
├─ deploy/
│  ├─ docker/                     # web.Dockerfile, api.Dockerfile
│  └─ k8s/
│     ├─ base/                    # Deployment, Service, Ingress, NetworkPolicy, PDB
│     └─ overlays/                # dev / prod
├─ tools/                         # 生成・検査スクリプト
├─ docs/
│  ├─ design.md
│  └─ adr/
├─ .github/workflows/ci.yaml
├─ package.json                   # pnpm workspace
├─ go.work
└─ Makefile                       # make gen / test / build
```

## 5. Go の依存ルール

```
adapter/http ──▶ usecase ──▶ domain
cmd          ──▶ すべて(組み立てのみ)
```

- `domain` は何にも依存しない
- `usecase` は interface(port)のみ知り、実装を知らない
- `adapter` 同士は直接呼ばない
- `internal/` 配下で外部参照を禁止
- CIで `depguard` により違反をビルド失敗にする

## 6. API 設計

### 規約

- ベースパス `/api/v1`。破壊的変更は `/v2` を並走
- エラーは RFC 9457(`application/problem+json`)
- 一覧はカーソルページネーション(`?cursor=&limit=`)
- 全リクエストに `X-Request-Id` を付与しログと紐付け
- 書き込み系は `Idempotency-Key` 対応
- 日時は RFC 3339、ID は文字列

### エンドポイント

| Phase | メソッド・パス | 内容 |
|---|---|---|
| **1** | `GET /healthz` | liveness |
| **1** | `GET /readyz` | readiness |
| 2 | `GET /api/v1/status` | 公開ステータス |
| 2 | `GET /api/v1/projects` | プロジェクトのメタ情報 |
| 3 | `GET /api/v1/feed` | 更新情報 |

**今回の実装範囲は Phase 1(`/healthz`、`/readyz`)のみ。**

### 連絡窓口を設けない理由

サイトのスタンスとして、連絡を取り合うことを目的にしない。
お問い合わせフォーム・メール・連絡先ページは設けない。About にその旨を書く。
副次的に、公開フォームが招くスパム・ヘッダインジェクション・通知先悪用といった攻撃面もできない。
方針を変える場合は `usecase/contact/` と `adapter/http` への追加で対応でき、
レート制限・サイズ上限・Origin 検査・Turnstile を同時に入れる。

## 7. 品質ゲート(CI)

1. `openapi.yaml` を Spectral で lint
2. `oasdiff` で `/v1` の破壊的変更を検出
3. `oapi-codegen`(Go)/ `openapi-typescript`(TS)の生成物差分があれば失敗
4. Go: `go vet` / `golangci-lint` / `go test -race`
5. Web: `astro check` / `tsc` / build

## 8. 拡張ポイント

- 新API: `usecase/<name>/` + `adapter/http/` にハンドラ + OpenAPI追記
- 永続化: `adapter/postgres/` を足し、port を実装して `cmd` で差し替え
- 新ページ: `content/` に Markdown を置く
- 認証: `adapter/http` のミドルウェアとして追加(usecase は不変)

## 9. K8s 配信

- web: 静的ファイルを nginx / Caddy で配信
- api: distroless / non-root / readOnlyRootFilesystem
- Ingress: `alsace.reeldev.jp`、`/api` と `/healthz` を api へ
- base に NetworkPolicy、リソース上限、PodDisruptionBudget

## 10. ノートテーマ

### 紙

- 背景: 生成り `#faf6ec` + 水色罫線(`repeating-linear-gradient`)
- 左に赤い縦マージン線、バインダー穴(円形の影)
- カードは軽い影と数度の傾き
- **罫線周期は本文 `line-height` と同値(32px)で `tokens.css` に固定**

### カラー

| 用途 | 色 |
|---|---|
| 紙 | `#faf6ec` |
| 罫線 | `#cfe3ee` |
| インク | `#2b2f3a` |
| 赤ペン | `#d9534f` |
| 蛍光ペン | `#fff3a3` |
| 付箋 | `#ffd966` / `#9fd8c4` / `#f2a7b8` |

### フォント

- 見出し: Klee One
- 本文: Zen Kaku Gothic New
- コード: JetBrains Mono
- アクセント: Caveat

### 装飾パーツ

マスキングテープ / 付箋 / 蛍光ペン下線 / スタンプ / ドッグイヤー / 手書き風SVG下線

### 技術要素の表現

- コードブロック: 方眼紙に貼ったメモ風
- 構成図: 手書き風SVG
- ステータス: 点検表のチェックボックス
- ADR: 赤ペン枠の「決定事項」

### レイアウト

- PC: 中央にノート(最大幅 約860px)、右上に付箋タブ
- スマホ: 罫線とマージンは維持、バインダー穴は非表示、ナビは下部タブ
- ダークモード: 黒板ノート風(深緑 + チョーク色)。後回し可

## 11. サイトマップ

```
/            表紙ノート(お知らせ・プロジェクトの見出しを含む)
/news        お知らせ一覧(Phase 2c までは空表示で入口だけ)
/about       Alsace-systemについて
/projects    プロジェクト一覧
/projects/x  詳細
/admin/      管理画面(api 側。メニューのタブから辿れる)
```

連絡用のページは設けない。

## 12. 管理画面とコンテンツ管理(Phase 2)

詳細は [ADR-0003](adr/0003-admin-and-content.md) と [ADR-0004](adr/0004-token-vault.md)。
この節が、第 9 節(K8s 配信)の nginx 構成と `/healthz` の Ingress 公開より優先する。

- イメージは `web`(Astro SSR / Node)と `api`(Go)の 2 つ
- パス: `/` → web、`/admin/*` `/media/*` `/api/*` → api
- 管理画面で編集するもの: About などの文言、お知らせ(画像付き、下書き・公開・ピン留め)
- 保存: SQLite(PVC)。画像も同じ PVC
- トークン(Discord など): K8s Secret で管理し、管理画面では扱わない(ADR-0004)
- シークレット生成: `make secrets | kubectl create -f -`(初回)、トークンは `make tokens`
- 管理画面の認証: 初期設定ではパスワードのみ。二段階認証(TOTP)は設定が済んでから
  `make secrets-totp` で共有鍵を発行し、`ADMIN_TOTP_SECRET` を Secret に追加して後付けする(ADR-0010)

| Phase | 内容 |
|---|---|
| 2a | 認証、SQLite の土台、ダッシュボード |
| 2b | 文言・ページの編集、公開の読み取り API、web の SSR 化 |
| 2c | お知らせと画像 |

## 13. 実装ステップ

1. [x] 設計(本書)
2. [ ] ディレクトリ雛形、Makefile、go.work、openapi.yaml 骨格
3. [ ] 表紙ページの HTML モック
4. [ ] Go API Phase 1 実装
5. [ ] Astro 雛形とテーマ実装
6. [ ] Dockerfile / K8s manifests / CI
