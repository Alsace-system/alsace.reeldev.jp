import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fallback from "./fallback.json";
import { getPage, getProject, getProjects, getTexts, resetCacheForTests } from "./client";

const fetchMock = vi.fn();

function json(body: unknown, etag = '"v1"', status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ETag: etag },
  });
}

const ANY_KEY = Object.keys(fallback.texts)[0];

beforeEach(() => {
  resetCacheForTests();
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-12-04T00:00:00Z"));
  vi.spyOn(console, "warn").mockImplementation(() => {});
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("getTexts", () => {
  it("新鮮な間は api を呼ばない", async () => {
    fetchMock.mockImplementation(async () => json({ texts: { [ANY_KEY]: "API の文言" } }));

    expect((await getTexts())[ANY_KEY]).toBe("API の文言");
    vi.advanceTimersByTime(29_000);
    expect((await getTexts())[ANY_KEY]).toBe("API の文言");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("古くなったら ETag で再検証し、304 なら手元の内容を使う", async () => {
    fetchMock.mockImplementationOnce(async () => json({ texts: { [ANY_KEY]: "v1" } }, '"abc"'));
    await getTexts();

    vi.advanceTimersByTime(31_000);
    fetchMock.mockImplementationOnce(async () => new Response(null, { status: 304 }));
    expect((await getTexts())[ANY_KEY]).toBe("v1");

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock.mock.calls[1][1].headers["If-None-Match"]).toBe('"abc"');

    // 304 で検証し直したので、また 30 秒は api を呼ばない
    vi.advanceTimersByTime(10_000);
    await getTexts();
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("変更されていれば新しい内容に差し替わる", async () => {
    fetchMock.mockImplementationOnce(async () => json({ texts: { [ANY_KEY]: "旧" } }, '"1"'));
    await getTexts();
    vi.advanceTimersByTime(31_000);
    fetchMock.mockImplementationOnce(async () => json({ texts: { [ANY_KEY]: "新" } }, '"2"'));
    expect((await getTexts())[ANY_KEY]).toBe("新");
  });

  it("api に無いキーは fallback で補う", async () => {
    fetchMock.mockImplementation(async () => json({ texts: {} }));
    const t = await getTexts();
    for (const [k, v] of Object.entries(fallback.texts)) expect(t[k]).toBe(v);
  });

  it("一度も取得できていないときは fallback を返し、直後は api を呼び直さない", async () => {
    fetchMock.mockRejectedValue(new Error("connection refused"));

    const t = await getTexts();
    expect(t).toEqual(fallback.texts);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    vi.advanceTimersByTime(5_000);
    await getTexts();
    expect(fetchMock).toHaveBeenCalledTimes(1); // RETRY_MS の間は呼ばない

    vi.advanceTimersByTime(6_000);
    fetchMock.mockImplementation(async () => json({ texts: { [ANY_KEY]: "復旧" } }));
    expect((await getTexts())[ANY_KEY]).toBe("復旧");
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("api が落ちても、最後に取得した内容を出し続ける(stale 配信)", async () => {
    fetchMock.mockImplementationOnce(async () => json({ texts: { [ANY_KEY]: "最後の内容" } }));
    await getTexts();

    vi.advanceTimersByTime(31_000);
    fetchMock.mockRejectedValue(new Error("down"));
    expect((await getTexts())[ANY_KEY]).toBe("最後の内容");

    // 失敗の直後は呼ばず、10 秒後に再試行する
    vi.advanceTimersByTime(5_000);
    expect((await getTexts())[ANY_KEY]).toBe("最後の内容");
    expect(fetchMock).toHaveBeenCalledTimes(2);
    vi.advanceTimersByTime(6_000);
    await getTexts();
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });

  it("5xx も失敗として扱い、stale を使う", async () => {
    fetchMock.mockImplementationOnce(async () => json({ texts: { [ANY_KEY]: "OK" } }));
    await getTexts();
    vi.advanceTimersByTime(31_000);
    fetchMock.mockImplementationOnce(async () => new Response("oops", { status: 503 }));
    expect((await getTexts())[ANY_KEY]).toBe("OK");
  });

  it("同時のリクエストは 1 回の取得にまとめる", async () => {
    fetchMock.mockImplementation(async () => json({ texts: { [ANY_KEY]: "x" } }));
    await Promise.all([getTexts(), getTexts(), getTexts()]);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});

describe("getPage", () => {
  const apiPage = { slug: "about", title: "API の題", html: "<p>本文</p>", updatedAt: "2026-12-03T10:00:00Z" };

  it("api のページを返す", async () => {
    fetchMock.mockImplementation(async () => json(apiPage));
    expect(await getPage("about")).toEqual({ title: "API の題", html: "<p>本文</p>", updatedAt: "2026-12-03T10:00:00Z" });
    expect(String(fetchMock.mock.calls[0][0])).toContain("/api/v1/pages/about");
  });

  it("api が 404 を返したら null(fallback は使わない)", async () => {
    fetchMock.mockImplementation(async () => new Response("{}", { status: 404 }));
    expect(await getPage("about")).toBeNull();
  });

  it("api が使えないときは fallback のページ", async () => {
    fetchMock.mockRejectedValue(new Error("down"));
    const p = await getPage("about");
    expect(p).not.toBeNull();
    expect(p?.title).toBe(fallback.pages.about.title);
    expect(p?.html).toBe(fallback.pages.about.html);
    expect(p?.updatedAt).toBeNull();
  });

  it("api が使えず fallback にも無い slug は null", async () => {
    fetchMock.mockRejectedValue(new Error("down"));
    expect(await getPage("unknown")).toBeNull();
  });

  it("slug は URL エンコードして送る", async () => {
    fetchMock.mockImplementation(async () => new Response("{}", { status: 404 }));
    await getPage("../admin");
    expect(String(fetchMock.mock.calls[0][0])).toContain("/api/v1/pages/..%2Fadmin");
  });
});

describe("getProjects", () => {
  const item = {
    slug: "alsace-site",
    title: "alsace.reeldev.jp",
    summary: "このサイト",
    status: "ACTIVE",
    stack: "Go + Astro",
    hasDetail: true,
  };

  it("公開中のプロジェクトの一覧を返す", async () => {
    fetchMock.mockImplementation(async () => json({ projects: [item] }));
    expect(await getProjects()).toEqual([item]);
    expect(String(fetchMock.mock.calls[0][0])).toContain("/api/v1/projects");
  });

  it("一件も無ければ空の配列", async () => {
    fetchMock.mockImplementation(async () => json({ projects: [] }));
    expect(await getProjects()).toEqual([]);
  });

  it("api が使えず手元にも無ければ空の配列", async () => {
    fetchMock.mockRejectedValue(new Error("down"));
    expect(await getProjects()).toEqual([]);
  });

  it("api が落ちても、最後に取得した一覧を出し続ける(stale 配信)", async () => {
    fetchMock.mockImplementationOnce(async () => json({ projects: [item] }));
    await getProjects();
    vi.advanceTimersByTime(31_000);
    fetchMock.mockRejectedValue(new Error("down"));
    expect(await getProjects()).toEqual([item]);
  });
});

describe("getProject", () => {
  const detail = {
    slug: "alsace-site",
    title: "alsace.reeldev.jp",
    summary: "このサイト",
    status: "ACTIVE",
    stack: "Go + Astro",
    html: "<p>本文</p>",
    updatedAt: "2026-12-03T10:00:00Z",
  };

  it("api のプロジェクトを返す", async () => {
    fetchMock.mockImplementation(async () => json(detail));
    expect(await getProject("alsace-site")).toEqual(detail);
    expect(String(fetchMock.mock.calls[0][0])).toContain("/api/v1/projects/alsace-site");
  });

  it("api が 404 を返したら null(未公開を含む)", async () => {
    fetchMock.mockImplementation(async () => new Response("{}", { status: 404 }));
    expect(await getProject("draft-one")).toBeNull();
  });

  it("api が使えず手元にも無ければ null", async () => {
    fetchMock.mockRejectedValue(new Error("down"));
    expect(await getProject("alsace-site")).toBeNull();
  });

  it("slug は URL エンコードして送る", async () => {
    fetchMock.mockImplementation(async () => new Response("{}", { status: 404 }));
    await getProject("../admin");
    expect(String(fetchMock.mock.calls[0][0])).toContain("/api/v1/projects/..%2Fadmin");
  });
});
