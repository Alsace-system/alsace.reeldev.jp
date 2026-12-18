/**
 * 公開サイト(web)側で /admin を開いたときの誘導先を決める。
 *
 * 管理画面の実体は api(Go)側にある。本番は Ingress が同一オリジンの
 * /admin/* を api へ振り分けるので、web に届くのは末尾スラッシュ無しの
 * /admin だけで、それは /admin/ へ寄せればよい。
 *
 * ローカル開発では web(4321)と api(8080)が別オリジンなので、
 * 開発時(astro dev)は /admin も /admin/... も api のオリジンへ
 * 直接リダイレクトする。
 *
 * 判定を開発モードだけに限るのは、@astrojs/node が context.url の
 * ホスト名を実際の Host ヘッダではなく localhost にすることがあり、
 * ホスト名で本番/手元を区別できないため。本番で api のオリジン
 * (クラスタ内の Service 名)へ誘導してしまう事故を避ける。
 */
export interface AdminRedirectOptions {
  /** astro dev で動いているか(import.meta.env.DEV) */
  dev: boolean;
  /** api のベースURL。未指定ならローカル既定の http://localhost:8080 */
  apiBaseUrl?: string;
}

/** 誘導が不要なら null。必要なら Location ヘッダに入れる文字列を返す。 */
export function adminRedirectTarget(url: URL, options: AdminRedirectOptions): string | null {
  const { pathname, search } = url;
  if (pathname !== "/admin" && !pathname.startsWith("/admin/")) return null;

  if (!options.dev) {
    // 本番: /admin/* は Ingress が api へ振り分ける。web に届いた
    // /admin(スラッシュ無し)だけを /admin/ へ寄せる。
    return pathname === "/admin" ? `/admin/${search}` : null;
  }

  const base = (options.apiBaseUrl ?? "http://localhost:8080").replace(/\/+$/, "");
  const path = pathname === "/admin" ? "/admin/" : pathname;
  const target = `${base}${path}${search}`;

  // API_BASE_URL が web 自身を指している設定ミスのときに
  // リダイレクトループにしない(/admin/ はそのまま 404 になる)。
  try {
    if (new URL(target).origin === url.origin && pathname !== "/admin") return null;
  } catch {
    return null;
  }
  return target;
}

/**
 * 通常ページの末尾スラッシュを外した URL を返す(不要なら null)。
 *
 * astro.config.mjs の trailingSlash は /admin/ を middleware で拾うため
 * "ignore" にしてある。その代わり、URL の方針(末尾スラッシュ無し)は
 * ここで守る。/admin 配下と /api 配下には介入しない
 * (前者は adminRedirectTarget、後者は api 側の管轄)。
 */
export function trailingSlashRedirectTarget(url: URL): string | null {
  const { pathname, search } = url;
  if (pathname.length <= 1 || !pathname.endsWith("/")) return null;
  if (pathname === "/admin/" || pathname.startsWith("/admin/")) return null;
  if (pathname.startsWith("/api/")) return null;
  return `${pathname.replace(/\/+$/, "")}${search}`;
}
