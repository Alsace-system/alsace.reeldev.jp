# ADR-0006: コード生成の代わりに、契約テストで契約と実装を一致させる

- Status: Accepted(ADR-0002 の「Phase 2 で oapi-codegen に切り替える」を取り下げ)
- Date: 2026-12-03

## Context

ADR-0002 では、入力を受けるエンドポイントが増える時点で、oapi-codegen による Go のコード生成へ
切り替える予定だった。目的は「契約(`api/openapi.yaml`)と実装のずれを防ぐこと」。

Phase 2b で公開の読み取り API(`/api/v1/site-texts`、`/api/v1/pages/{slug}`)を追加するが、
生成コードを導入すると、生成物のコミットと再生成の運用、生成された型への依存が増える。
エンドポイントも少なく、手書きのハンドラのほうが、キャッシュ(ETag / 304)などの細かい挙動を制御しやすい。

## Decision

1. Go のハンドラは手書きのままとし、**oapi-codegen は使わない**(`api/oapi-codegen.yaml` は不要)
2. 目的は、**契約テスト**で達成する。`internal/contract` が `api/openapi.yaml` を読み込み、
   ハンドラの実際の応答を、次の点で検証する(テストからのみ使う)
   - その path / method / ステータスが契約に書かれていること
   - Content-Type が契約にあること
   - 本文が、スキーマ(型・required・enum・date-time)に合うこと
   - **契約に無い項目が、応答に混ざっていないこと**(additionalProperties の指定が無ければ違反として扱う)
3. 契約に新しい応答を足したら、対応するテストを必ず足す。契約に無いステータスは、テストで検出される
4. TypeScript の型は、契約から `openapi-typescript` で生成する(`make gen`)。web の SSR 化で使う
5. `internal/contract` は OpenAPI の一部機能(このリポジトリの契約で使う範囲)だけに対応する。
   対応外の書き方(`allOf`、`oneOf`、`anyOf` など)は、契約に足す前に検証器を拡張する

## Consequences

- 実装を契約に合わせる責任は、テストにある。契約を変えたのにテストを足さないと、ずれは検出されない
- 生成コードが無いので、契約の変更が自動ではハンドラに反映されない。ハンドラは手で直す
- エンドポイントが増えて手書きが負担になったら、生成の導入を再検討する
- `api/openapi.yaml` に書く機能を、検証器の対応範囲に制限する必要がある(`$ref` は対応済み)
