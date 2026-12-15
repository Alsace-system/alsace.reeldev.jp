/**
 * api(Go)から、管理画面で編集できる文言・ページ・プロジェクトを取得する。サーバ側(SSR)でだけ使う。
 *
 * 方針:
 *  - 取得結果はメモリにキャッシュする。新鮮な間(FRESH_MS)は api を呼ばない
 *  - 古くなったら ETag で再検証する(変更なしなら 304 で本文は転送されない)
 *  - api が落ちている・遅いときは、最後に取得した内容を出し続ける(stale 配信)
 *  - 一度も取得できていないときは、文言とページは fallback.json(Go の既定値から生成)を使う。
 *    プロジェクトには既定値が無いので、空の一覧 / null になる(呼び出し側で空表示・404 にする)
 *  - 失敗した直後は RETRY_MS の間、api を呼び直さない(落ちている api に負荷をかけず、遅延も避ける)
 *
 * api の応答の型は、契約(api/openapi.yaml)から生成した schema.d.ts を使う。
 */
import type { components } from "./schema";
import fallback from "./fallback.json";

type SiteTexts = components["schemas"]["SiteTexts"];
type ApiPage = components["schemas"]["Page"];
type ProjectList = components["schemas"]["ProjectList"];

/** 公開中のプロジェクトの概要。hasDetail が false のものは詳細ページが無い。 */
export type ProjectSummary = components["schemas"]["ProjectSummary"];
/** 公開中のプロジェクトの詳細。html は Markdown から変換済み(生 HTML は除去済み)。 */
export type ProjectDetail = components["schemas"]["ProjectDetail"];

export interface PageContent {
  title: string;
  html: string;
  updatedAt: string | null;
}

const FRESH_MS = 30_000;
const RETRY_MS = 10_000;
const TIMEOUT_MS = 2_000;

interface Entry {
  value: unknown;
  etag: string | null;
  checkedAt: number;
}

type Outcome = { kind: "ok"; value: unknown } | { kind: "not-found" } | { kind: "unavailable" };

const cache = new Map<string, Entry>();
const failedAt = new Map<string, number>();
const inflight = new Map<string, Promise<Outcome>>();

function baseUrl(): string {
  return (process.env.API_BASE_URL ?? "http://localhost:8080").replace(/\/+$/, "");
}

/** テスト用: 状態を捨てる。 */
export function resetCacheForTests(): void {
  cache.clear();
  failedAt.clear();
  inflight.clear();
}

async function revalidate(path: string, prev: Entry | undefined, now: number): Promise<Outcome> {
  try {
    const headers: Record<string, string> = { Accept: "application/json" };
    if (prev?.etag) headers["If-None-Match"] = prev.etag;

    const res = await fetch(baseUrl() + path, { headers, signal: AbortSignal.timeout(TIMEOUT_MS) });

    if (res.status === 304 && prev) {
      prev.checkedAt = now;
      failedAt.delete(path);
      return { kind: "ok", value: prev.value };
    }
    if (res.status === 404) {
      cache.delete(path);
      failedAt.delete(path);
      return { kind: "not-found" };
    }
    if (!res.ok) throw new Error(`api ${path}: status ${res.status}`);

    const value: unknown = await res.json();
    cache.set(path, { value, etag: res.headers.get("etag"), checkedAt: now });
    failedAt.delete(path);
    return { kind: "ok", value };
  } catch (err) {
    failedAt.set(path, now);
    console.warn(`[api] ${path} を取得できません:`, err instanceof Error ? err.message : err);
    return { kind: "unavailable" };
  }
}

/** キャッシュを通して path の JSON を返す。取得できないときは unavailable。 */
async function load(path: string): Promise<Outcome> {
  const now = Date.now();
  const cached = cache.get(path);

  if (cached && now - cached.checkedAt < FRESH_MS) {
    return { kind: "ok", value: cached.value };
  }
  // 直前に失敗していれば、api を呼ばずに手元の内容で済ます
  const failed = failedAt.get(path);
  if (failed !== undefined && now - failed < RETRY_MS) {
    return cached ? { kind: "ok", value: cached.value } : { kind: "unavailable" };
  }

  // 同じ path への同時リクエストは 1 回にまとめる
  let pending = inflight.get(path);
  if (!pending) {
    pending = revalidate(path, cached, now).finally(() => inflight.delete(path));
    inflight.set(path, pending);
  }
  const out = await pending;
  if (out.kind === "unavailable" && cached) return { kind: "ok", value: cached.value }; // stale 配信
  return out;
}

/**
 * 文言の一覧(キー → 文言)。
 * api が使えないときは fallback の既定値。api に無いキーも fallback で補う。
 */
export async function getTexts(): Promise<Record<string, string>> {
  const out = await load("/api/v1/site-texts");
  if (out.kind === "ok") {
    return { ...fallback.texts, ...(out.value as SiteTexts).texts };
  }
  return { ...fallback.texts };
}

/**
 * ページを 1 つ返す。api が「無い」と答えたときは null。
 * api が使えず、fallback にも無いときも null(呼び出し側で 404 にする)。
 */
export async function getPage(slug: string): Promise<PageContent | null> {
  const out = await load(`/api/v1/pages/${encodeURIComponent(slug)}`);
  if (out.kind === "ok") {
    const p = out.value as ApiPage;
    return { title: p.title, html: p.html, updatedAt: p.updatedAt };
  }
  if (out.kind === "not-found") return null;

  const fb = (fallback.pages as Record<string, { title: string; html: string }>)[slug];
  return fb ? { title: fb.title, html: fb.html, updatedAt: null } : null;
}

/**
 * 公開中のプロジェクトの一覧(表示順は api が決める)。
 * api が使えず、手元にも無いときは空の配列(呼び出し側で空表示にする)。
 */
export async function getProjects(): Promise<ProjectSummary[]> {
  const out = await load("/api/v1/projects");
  if (out.kind === "ok") {
    const projects = (out.value as ProjectList).projects;
    return Array.isArray(projects) ? projects : [];
  }
  return [];
}

/**
 * 公開中のプロジェクトを 1 つ返す。api が「無い」(未公開を含む)と答えたときは null。
 * api が使えず、手元にも無いときも null(呼び出し側で 404 にする)。
 */
export async function getProject(slug: string): Promise<ProjectDetail | null> {
  const out = await load(`/api/v1/projects/${encodeURIComponent(slug)}`);
  if (out.kind === "ok") return out.value as ProjectDetail;
  return null;
}
