# ADR-0007: web の SSR 化と、api 停止時の挙動

- Status: Accepted
- Date: 2026-12-04

## Context

ADR-0003 で、About などの文言を管理画面から編集できるように、web を SSR(Node)にすると決めた。
一方、これまで「api が落ちても公開サイトの閲覧は止まらない」ことを設計の原則にしてきた。
SSR にすると、表示のたびに api へ依存しうるので、この原則を守る仕組みが要る。

## Decision

1. web は Astro の Node アダプタ(standalone)で SSR する。api から取る内容は、表紙と一覧の文言、About のみ
2. **ノート・プロジェクトの個別ページは、ビルド時に静的生成**(`prerender = true`)する。api に依存しない
3. api からの取得は `src/lib/api/client.ts` に集約する。
   - メモリにキャッシュし、30 秒の間は api を呼ばない
   - 古くなったら ETag(`If-None-Match`)で再検証する。変更なしなら 304 で本文は転送されない
   - 取得に失敗(接続エラー・タイムアウト 2 秒・5xx)したら、**最後に取得した内容を出し続ける**(stale 配信)
   - 失敗の直後 10 秒は、api を呼び直さない(落ちた api への負荷と、毎回のタイムアウト待ちを避ける)
   - 同じ path への同時リクエストは、1 回の取得にまとめる
4. **一度も取得できていない場合(web の再起動直後に api も落ちている等)は、フォールバックを使う**。
   フォールバックは `src/lib/api/fallback.json` で、Go の `registry.go` の既定値から
   `alsace-api content-fallback` で**生成**する。手で編集しない。
   `cmd/alsace-api/fallback_test.go` が、registry.go との差分を検出する
5. api が「ページは無い」(404)と答えたときは、フォールバックを使わず 404 にする
6. api の応答の型は、契約から生成した `schema.d.ts`(`pnpm --filter web gen:types`)を使う
7. web の死活確認 `/healthz` は、api に依存しない。api が落ちても web を再起動させない
8. api の場所は環境変数 `API_BASE_URL`(既定 `http://localhost:8080`)で指定する

## Consequences

- api が落ちていても、閲覧は続く。ただし、編集の反映は止まる(最後の内容のまま)
- api の編集が公開サイトに出るまで、最大 30 秒の遅れがある(web のキャッシュ)。
  api の応答にも `max-age=30` が付くので、間に CDN があると、さらに最大 30 秒遅れうる
- 文言の既定値は Go が正本で、web には生成したコピーがある。registry.go を変えたら
  `make fallback` を実行してコミットする(忘れると Go のテストが失敗する)
- web のプロセスが常駐する。静的サイト(nginx)より、メモリと運用の手間が増える
- ノート・プロジェクトは、Markdown を変更したらイメージの再ビルドが要る(従来どおり)
- 事前生成(prerender)されたページは、Node アダプタの静的配信で返されるため、
  Astro のミドルウェアを通らない。セキュリティヘッダ(CSP など)は、Ingress 側で付ける
- 表紙のリード文は、プレーンテキストになった(従来の蛍光ペン風の強調は、文言からは付けられない)
