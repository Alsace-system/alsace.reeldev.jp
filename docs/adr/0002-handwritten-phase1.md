# ADR-0002: Phase 1 の Go API は手書きとし、コード生成は Phase 2 から導入する

- Status: Accepted
- Date: 2026-12-01

## Context

ADR-0001 では `api/openapi.yaml` を正本とし、Go の型とサーバ I/F を oapi-codegen で生成する方針とした。
一方、Phase 1 のエンドポイントは `GET /healthz` と `GET /readyz` の 2 本だけで、
リクエストボディも持たない。生成物とツールチェーン(`go tool` の導入、生成コードの差分検査)の
維持コストのほうが大きい。

## Decision

- Phase 1 の Go ハンドラは `net/http` で手書きする
- `api/openapi.yaml` は引き続き契約の正本とする。手書き実装は契約に合わせる
- レスポンスの形(`Health`、RFC 9457 の `Problem`)は `router_test.go` で検証する
- 入力を受けるエンドポイントを追加する Phase 2 の時点で、oapi-codegen による生成に切り替える
  (`api/oapi-codegen.yaml` はそのために残してある)

## Consequences

- 当面 `make gen` が生成するのは TypeScript の型だけ
- 契約と実装のずれは、生成に切り替えるまでテストと目視で防ぐ必要がある
- エンドポイントが増えて手書きがつらくなったら、それが切り替えの合図
