-- 管理画面から編集するプロジェクト(公式サイトの Projects に載せるもの)。
CREATE TABLE projects (
    slug       TEXT PRIMARY KEY,
    title      TEXT NOT NULL,
    summary    TEXT NOT NULL,
    status     TEXT NOT NULL,                 -- ACTIVE / WIP / DONE / ARCHIVED
    stack      TEXT NOT NULL DEFAULT '',      -- 使用技術
    body_md    TEXT NOT NULL DEFAULT '',      -- 詳細(Markdown)。空なら詳細ページなし
    sort_order INTEGER NOT NULL DEFAULT 100,  -- 小さいほど先に表示
    published  INTEGER NOT NULL DEFAULT 0,    -- 1 = 公開
    updated_at TEXT NOT NULL                  -- RFC 3339(UTC)
);

CREATE INDEX projects_order ON projects (sort_order, slug);
