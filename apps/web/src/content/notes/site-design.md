---
title: サイトの設計を固めた
date: 2026-12-01
summary: API は OpenAPI を正本にして、Go と TypeScript の型を生成する。
draft: true
---

このサイトは、Astro(静的出力)と Go の API で作る。

## 決めたこと

- 公開コンテンツは Markdown からビルド時に生成する
- API は `/healthz`、`/readyz`、`/api/v1/contact` の3つから始める
- 契約は `api/openapi.yaml` から変更する

```
$ curl https://alsace.reeldev.jp/healthz
{"status":"ok"}
```

> この記事はダミーです。後で書き換えます。
