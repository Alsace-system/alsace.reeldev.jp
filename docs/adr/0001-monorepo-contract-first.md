# ADR-0001: モノレポ構成と契約ファースト

- Status: Accepted
- Date: 2026-12-01

## Context

Alsace-system の公開サイトを Node.js(Astro)と Go で構成する。
フロントとAPIの境界が曖昧になると、型のずれと依存の逆流で破綻しやすい。

## Decision

1. 1リポジトリ(モノレポ)で `apps/web` と `apps/api` を管理する
2. `api/openapi.yaml` を契約の正本とし、Go と TypeScript の型は生成する
3. Go は `domain ← usecase ← adapter` の一方向依存とし、CIで検査する
4. 公開コンテンツは静的生成し、APIには載せない
5. 初期APIは Phase 1(healthz / readyz)のみ。連絡窓口(フォーム・メール・連絡先ページ)は設けない。連絡を取り合うことを目的にしないサイトとし、About に明記する

## Consequences

- 契約変更は必ず `openapi.yaml` から始める
- APIが停止しても閲覧は継続できる
- 永続化や認証は adapter の追加で対応でき、usecase は変更しない
- 生成コードは手編集不可。CIで差分を検出する
