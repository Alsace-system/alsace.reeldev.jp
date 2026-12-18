import { defineConfig } from "astro/config";
import node from "@astrojs/node";

// 公開サイトは Node で SSR する(ADR-0003)。
// 文言・About・プロジェクトは api から取得する(管理画面で編集できる)。
export default defineConfig({
  site: "https://alsace.reeldev.jp",
  output: "server",
  adapter: node({ mode: "standalone" }),
  // URL の方針は末尾スラッシュ無し。ただし "never" にすると /admin/ が
  // middleware より先に 404 になり、api 側の管理画面へ誘導できない。
  // そのため "ignore" にして、通常ページの末尾スラッシュは
  // src/middleware.ts がスラッシュ無しへ寄せる(見た目の方針は同じ)。
  trailingSlash: "ignore",
  server: { port: 4321 },
  vite: {
    server: {
      // 開発時のみ。本番は Ingress が /api を Go に振り分ける。
      // /admin はプロキシせず、src/middleware.ts が web 側の
      // /admin・/admin/ を http://localhost:8080/admin/ へリダイレクトする。
      // NavTabs の「管理画面」タブも開発時はそちらへ直接リンクする。
      proxy: {
        "/api": "http://localhost:8080",
      },
    },
  },
});
