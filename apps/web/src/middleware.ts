import { defineMiddleware } from "astro:middleware";
import { adminRedirectTarget, trailingSlashRedirectTarget } from "./lib/admin-redirect";

// 管理画面は api 側にある。web 側で /admin・/admin/ を開いても 404 に
// ならないよう、開発時は api のオリジンへ、本番は /admin/ へ誘導する。
// あわせて通常ページの末尾スラッシュを外して URL の方針を守る
// (詳細は lib/admin-redirect.ts と astro.config.mjs)。
export const onRequest = defineMiddleware((context, next) => {
  const adminTarget = adminRedirectTarget(context.url, {
    dev: import.meta.env.DEV,
    apiBaseUrl: process.env.API_BASE_URL,
  });
  if (adminTarget) return context.redirect(adminTarget, 302);

  if (context.request.method === "GET" || context.request.method === "HEAD") {
    const slashTarget = trailingSlashRedirectTarget(context.url);
    if (slashTarget) return context.redirect(slashTarget, 302);
  }
  return next();
});
