import { defineConfig } from "astro/config";
import node from "@astrojs/node";

// 公開サイトは Node で SSR する(ADR-0003)。
// 文言と About は api から取得し、ノート・プロジェクトは Markdown からビルド時に生成する。
export default defineConfig({
  site: "https://alsace.reeldev.jp",
  output: "server",
  adapter: node({ mode: "standalone" }),
  trailingSlash: "never",
  server: { port: 4321 },
  vite: {
    server: {
      // 開発時のみ。本番は Ingress が /api を Go に振り分ける。
      // /admin はプロキシしない: trailingSlash: "never" のため、Astro の開発サーバが
      // 末尾に / が付いた /admin/ をプロキシより先に 404 にする。開発中は http://localhost:8080/admin/ を直接開く。
      proxy: {
        "/api": "http://localhost:8080",
      },
    },
  },
});
