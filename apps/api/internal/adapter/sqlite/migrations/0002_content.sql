-- 管理画面から編集した文言とページ。
-- ここにあるのは「既定値からの上書き」だけで、行が無い項目は既定値が使われる。
CREATE TABLE site_texts (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL            -- RFC 3339(UTC)
);

CREATE TABLE pages (
    slug       TEXT PRIMARY KEY,
    title      TEXT NOT NULL,
    body_md    TEXT NOT NULL,           -- Markdown
    updated_at TEXT NOT NULL
);
