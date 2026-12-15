# ADR-0003: 管理画面とコンテンツ管理(Phase 2)

- Status: Accepted
- Date: 2026-12-02

## Context

About などの文言と、画像付きのお知らせを、管理画面から編集したい。
イメージ数は 2〜3 個に抑えたい。管理画面はドメインではなくパス(`/admin`)で提供する。
これまでの「公開コンテンツはビルド時に静的生成する」方針と、動的に編集する要件が衝突する。

## Decision

1. **コンテンツを 2 種類に分ける**
   - 開発ノート・プロジェクト紹介: リポジトリの Markdown(従来どおり。編集者は開発者)
   - About などの文言・お知らせ・画像: api が保存し、管理画面から編集する
2. **イメージは 2 つ**
   - `web`: Astro を Node アダプタで SSR する。表示時に api から取得し、メモリにキャッシュする。
     api 停止中は最後に取得した内容を表示し続ける(stale 配信)
   - `api`: Go の単一バイナリ。管理画面・公開の読み取り API・画像配信・保存を担う
3. **パス**: `/` → web、`/admin/*`・`/media/*`・`/api/*` → api。
   `/healthz`・`/readyz` は kubelet が Pod に直接アクセスするため Ingress には出さない
4. **管理画面は Go の `html/template` で描画し、バイナリに embed する**(Node のイメージを増やさない)
5. **保存は SQLite(CGO 不要の `modernc.org/sqlite`)を PVC に置く**。画像も同じ PVC にファイル保存。
   api は 1 レプリカ・`Recreate` で更新する。保存は usecase の port の裏に置き、将来 Postgres へ替えられるようにする
6. **画像**: JPEG / PNG / WebP のみ(SVG は拒否)、中身で判定、5MB 上限、JPEG は再エンコードして EXIF を除去、
   推測できない ID で配信する
7. **Markdown は Go(goldmark)で HTML にし、生 HTML は無効にする**
8. **API 契約**: `/api/v1` に公開の読み取り専用エンドポイントだけを足し、
   このタイミングで oapi-codegen による生成に切り替える(ADR-0002 の予告)。
   管理画面は HTML フォームなので OpenAPI の対象外とする
9. **認証**: 単一管理者、パスワード(argon2id)+ TOTP、署名付き Cookie(`Path=/admin`)、
   CSRF、厳格な CSP、ログインのレート制限、監査ログ

## Phases

- 2a: 認証、SQLite の土台、ダッシュボード
- 2b: 文言とページの編集、公開の読み取り API、web の SSR 化
- 2c: お知らせと画像

## Consequences

- 「API が落ちても閲覧は止まらない」は、web がキャッシュを持っている間に限る。
  api 停止中に web を再起動するとキャッシュが空になり、編集可能な文言は表示できない
- api は 1 レプリカのため、更新中にわずかな断が出る。許容する
- web の nginx 構成は廃止する。deploy の計画も SSR 前提で組み直す
