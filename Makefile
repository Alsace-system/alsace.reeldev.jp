.PHONY: help gen lint test build dev dev-api dev-web secrets secrets-totp tokens docker-api docker-web fallback

help:
	@echo "make gen      OpenAPI から TypeScript の型を生成"
	@echo "make lint     openapi lint + go vet + astro check"
	@echo "make test     go test -race"
	@echo "make build    web / api をビルド"
	@echo "make dev      API + web をまとめて起動 (scripts/dev.sh、Windows は scripts/dev.ps1)"
	@echo "make dev-api  Go API を起動 (:8080)"
	@echo "make dev-web  Astro dev server を起動"

gen:
	# Go は手書きで、契約との一致は契約テストで検証する(docs/adr/0006)。ここで生成するのは TS の型だけ。
	pnpm --filter web exec openapi-typescript ../../api/openapi.yaml -o src/lib/api/schema.d.ts

lint:
	pnpm dlx @stoplight/spectral-cli lint api/openapi.yaml
	cd apps/api && go vet ./... && golangci-lint run
	pnpm --filter web exec astro check

test:
	cd apps/api && go test -race ./...
	pnpm --filter web test

build:
	cd apps/api && go build -o ../../bin/alsace-api ./cmd/alsace-api
	pnpm --filter web build

# 動作チェック用に API + web をまとめて起動する。初回は .env.local(管理者パスワード含む)も自動生成
dev:
	bash ./scripts/dev.sh

dev-api:
	cd apps/api && go run ./cmd/alsace-api

dev-web:
	pnpm --filter web dev

# api の Docker イメージ(コンテキストはリポジトリのルート)
docker-api:
	docker build -f deploy/docker/api.Dockerfile -t alsace-api .

# web の Docker イメージ。事前に make gen と make fallback を実行し、結果をコミットしておく
docker-web:
	docker build -f deploy/docker/web.Dockerfile -t alsace-web .

# web のフォールバック(既定の文言とページ)を registry.go から生成する。registry.go を変えたら実行する
fallback:
	cd apps/api && go run ./cmd/alsace-api content-fallback -o ../web/src/lib/api/fallback.json

# 初回のみ: Cookie 署名鍵と管理者パスワードの Secret を作る。既存があれば create が失敗して上書きを防ぐ
# 例: make secrets | kubectl create -f -
# 初期設定ではパスワードのみ。二段階認証は設定が済んでから make secrets-totp で後付けする
secrets:
	@cd apps/api && go run ./cmd/alsace-api secrets init

# 二段階認証(TOTP)の後付け: 共有鍵を発行する。認証アプリに登録してから
# ADMIN_TOTP_SECRET を Secret に追加して再起動すると、ログインにコードも必須になる
secrets-totp:
	@cd apps/api && go run ./cmd/alsace-api secrets totp

# Discord などのトークン: secrets/tokens.env から Secret(alsace-tokens)を作る・更新する。何度でも実行できる
# 事前に secrets/tokens.env.example を tokens.env にコピーして値を入れる
tokens:
	kubectl create secret generic alsace-tokens -n alsace --from-env-file=secrets/tokens.env --dry-run=client -o yaml | kubectl apply -f -
