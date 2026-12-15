# ADR-0004: トークンは K8s Secret で扱い、アプリ内の保管庫は作らない

- Status: Accepted(旧案「アプリ内のトークン保管庫」を取り下げ)
- Date: 2026-12-02

## Context

Discord のトークンなど、外部サービスの認証情報を扱う必要がある。
当初は管理画面から保存する保管庫(アプリ内で暗号化して DB に保存)を設計・実装したが、
保管庫を自前で持つこと自体を避けたいという判断になった。

## Decision

1. トークンは **K8s の Secret** として管理し、アプリは環境変数で受け取る。DB・管理画面・イメージには置かない
2. 設定は、Git に入れないローカルファイル `secrets/tokens.env` に `KEY=value` で書き、
   `make tokens` で Secret(`alsace-tokens`)に反映する。何度実行しても同じ結果になる
3. Cookie の署名鍵(`SESSION_KEYS`)は別の Secret(`alsace-secrets`)とし、
   `make secrets | kubectl create -f -` で生成する。`create` なので、既存の鍵を誤って上書きしない
4. 管理画面ではトークンを扱わない
5. トークンの更新は、`tokens.env` を直して `make tokens` を実行し、Pod を再起動する

## Consequences

- DB(PVC)やバックアップが漏れても、トークンは含まれない
- 管理画面からトークンを差し替えることはできない。運用者が kubectl を使う
- Secret の保護はクラスタの設定に依存する。etcd の保存時暗号化と、Secret を読める RBAC の限定を行うこと
- 値を Git で管理したくなった場合は、SOPS や Sealed Secrets を後付けできる(アプリの変更は不要)
- 実装済みだった `internal/usecase/vault` は不要になったため削除する
