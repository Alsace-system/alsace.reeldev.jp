import type { APIRoute } from "astro";

// プロセスが生きているかだけを返す。api の状態には依存させない
// (api が落ちても、web は最後の内容で配信を続けるため、web を再起動させない)。
export const prerender = false;

export const GET: APIRoute = () =>
  new Response(JSON.stringify({ status: "ok" }), {
    headers: { "Content-Type": "application/json", "Cache-Control": "no-store" },
  });
