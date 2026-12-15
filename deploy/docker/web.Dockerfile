# syntax=docker/dockerfile:1
#
# web(Astro SSR)のイメージ。ビルドコンテキストはリポジトリのルート。
#   docker build -f deploy/docker/web.Dockerfile -t alsace-web .
#
# ビルドの前提(リポジトリにコミットされていること):
#   - pnpm-lock.yaml(pnpm install で更新したもの)
#   - apps/web/src/lib/api/schema.d.ts   (make gen)
#   - apps/web/src/lib/api/fallback.json (go run ./cmd/alsace-api content-fallback -o ...)

ARG NODE_VERSION=24

FROM node:${NODE_VERSION}-alpine AS base
WORKDIR /repo
# pnpm 12(ルートに package.json が無いので、corepack ではなく直接入れる。lockfile を作った版に合わせる)
RUN npm install -g pnpm@12
COPY pnpm-workspace.yaml pnpm-lock.yaml ./
COPY apps/web/package.json apps/web/

# 実行時に必要な依存だけ(devDependencies を含めない)
FROM base AS deps
RUN --mount=type=cache,id=pnpm-store,target=/pnpm-store \
    pnpm install --frozen-lockfile --prod --filter web --store-dir /pnpm-store

FROM base AS build
RUN --mount=type=cache,id=pnpm-store,target=/pnpm-store \
    pnpm install --frozen-lockfile --filter web --store-dir /pnpm-store
COPY apps/web/ apps/web/
RUN pnpm --filter web build

FROM node:${NODE_VERSION}-alpine AS runtime
ENV NODE_ENV=production HOST=0.0.0.0 PORT=4321
# pnpm の node_modules は、ルートの仮想ストアへのシンボリックリンクで構成される。
# 同じ配置(/repo/node_modules と /repo/apps/web/node_modules)を保ったままコピーする。
COPY --from=deps /repo/node_modules /repo/node_modules
WORKDIR /repo/apps/web
COPY --from=deps /repo/apps/web/node_modules ./node_modules
COPY --from=build /repo/apps/web/dist ./dist
COPY apps/web/package.json ./

# api の場所(クラスタ内の Service 名)。実行時に指定する。
ENV API_BASE_URL=http://alsace-api:8080

USER node
EXPOSE 4321
CMD ["node", "./dist/server/entry.mjs"]
