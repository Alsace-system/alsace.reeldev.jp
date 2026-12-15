# syntax=docker/dockerfile:1
#
# alsace-api のイメージ。ビルドコンテキストはリポジトリのルート。
#   docker build -f deploy/docker/api.Dockerfile -t alsace-api .
#
# 単一の静的バイナリ(CGO 不要)を distroless(シェルなし・non-root)に載せる。
# 管理画面のテンプレートと CSS はバイナリに埋め込み済みなので、他のファイルは要らない。

# go.mod の go の行以上にすること(現在 1.26.0)
ARG GO_VERSION=1.26

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
# go.work はコンテナ内では使わない(apps/api だけをビルドする)
ENV CGO_ENABLED=0 GOWORK=off

COPY apps/api/go.mod apps/api/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY apps/api/ ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/alsace-api ./cmd/alsace-api

# distroless にはシェルがないので、データ用ディレクトリはここで作って所有者を合わせる。
RUN mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/alsace-api /alsace-api
# SQLite は WAL で -wal / -shm も作るため、ファイルではなくディレクトリが書き込み可能である必要がある。
# 65532 は distroless の nonroot。K8s の PVC を使うときは fsGroup: 65532 を指定する。
COPY --from=build --chown=65532:65532 /out/data /data

ENV ADDR=:8080 \
    DB_PATH=/data/alsace.db

USER 65532:65532
EXPOSE 8080
VOLUME ["/data"]

# 引数なしは serve。シークレット生成は: docker run --rm alsace-api secrets init
ENTRYPOINT ["/alsace-api"]
CMD ["serve"]
