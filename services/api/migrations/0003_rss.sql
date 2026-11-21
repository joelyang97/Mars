-- +goose Up
CREATE TABLE rss_feeds (
    id              uuid        PRIMARY KEY,
    url             text        NOT NULL,
    title           text        NOT NULL DEFAULT '',
    last_fetched_at timestamptz,
    last_error      text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now()
);

-- 同一个源只订阅一次，重复由唯一索引兜底
CREATE UNIQUE INDEX rss_feeds_url_uniq ON rss_feeds (url);

CREATE TABLE rss_items (
    id           uuid        PRIMARY KEY,
    feed_id      uuid        NOT NULL REFERENCES rss_feeds (id) ON DELETE CASCADE,
    guid         text        NOT NULL,
    title        text        NOT NULL,
    summary      text        NOT NULL DEFAULT '',
    link         text        NOT NULL DEFAULT '',
    published_at timestamptz NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- 去重靠 (feed_id, guid)：RSS 的 guid 与 Atom 的 id 都落在这列
CREATE UNIQUE INDEX rss_items_feed_guid_uniq ON rss_items (feed_id, guid);
CREATE INDEX rss_items_published_idx ON rss_items (published_at DESC);
CREATE INDEX rss_items_feed_published_idx ON rss_items (feed_id, published_at DESC);

-- +goose Down
DROP TABLE rss_items;
DROP TABLE rss_feeds;
