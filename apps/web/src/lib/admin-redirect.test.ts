import { describe, expect, it } from "vitest";
import { adminRedirectTarget, trailingSlashRedirectTarget } from "./admin-redirect";

const dev = { dev: true };
const prod = { dev: false };

describe("adminRedirectTarget", () => {
  it("開発時は web 側の /admin を api 側の /admin/ へ誘導する", () => {
    expect(adminRedirectTarget(new URL("http://localhost:4321/admin"), dev)).toBe(
      "http://localhost:8080/admin/",
    );
  });

  it("開発時は /admin/ や配下のパス・クエリも api 側へそのまま誘導する", () => {
    expect(adminRedirectTarget(new URL("http://localhost:4321/admin/"), dev)).toBe(
      "http://localhost:8080/admin/",
    );
    expect(
      adminRedirectTarget(new URL("http://localhost:4321/admin/login?next=%2Fadmin%2F"), dev),
    ).toBe("http://localhost:8080/admin/login?next=%2Fadmin%2F");
  });

  it("API_BASE_URL があればそのオリジンへ誘導する", () => {
    expect(
      adminRedirectTarget(new URL("http://localhost:4321/admin"), {
        dev: true,
        apiBaseUrl: "http://localhost:18080/",
      }),
    ).toBe("http://localhost:18080/admin/");
  });

  it("本番ビルドでは localhost でも api のオリジンへは誘導しない", () => {
    // @astrojs/node は context.url のホスト名を localhost にすることが
    // あるため、ホスト名では本番と手元を区別できない。内部の
    // Service 名へ誘導しないよう、開発モード以外は相対パスに寄せる。
    expect(
      adminRedirectTarget(new URL("http://localhost:4321/admin"), {
        dev: false,
        apiBaseUrl: "http://alsace-api:8080",
      }),
    ).toBe("/admin/");
  });

  it("本番ドメインでは /admin だけを /admin/ へ寄せ、配下は触らない", () => {
    expect(adminRedirectTarget(new URL("https://alsace.reeldev.jp/admin"), prod)).toBe("/admin/");
    expect(adminRedirectTarget(new URL("https://alsace.reeldev.jp/admin/"), prod)).toBeNull();
    expect(adminRedirectTarget(new URL("https://alsace.reeldev.jp/admin/login"), prod)).toBeNull();
  });

  it("管理画面以外のパスには介入しない", () => {
    for (const path of ["/", "/news", "/about", "/administrator", "/admn"]) {
      expect(adminRedirectTarget(new URL(`http://localhost:4321${path}`), dev)).toBeNull();
    }
  });
});

describe("trailingSlashRedirectTarget", () => {
  it("通常ページの末尾スラッシュを外す", () => {
    expect(trailingSlashRedirectTarget(new URL("http://localhost:4321/news/"))).toBe("/news");
    expect(trailingSlashRedirectTarget(new URL("http://localhost:4321/about/?x=1"))).toBe(
      "/about?x=1",
    );
  });

  it("ルート・スラッシュ無し・管理画面・api には介入しない", () => {
    for (const path of ["/", "/news", "/admin/", "/admin/login/", "/api/v1/projects/"]) {
      expect(trailingSlashRedirectTarget(new URL(`http://localhost:4321${path}`))).toBeNull();
    }
  });
});
