-- +goose Up
CREATE TABLE world_clock_zones (
    id         uuid        PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    timezone   text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- 同一个用户不能重复添加同一个 IANA 时区；索引同时服务按用户读取。
CREATE UNIQUE INDEX world_clock_zones_user_timezone_uniq
    ON world_clock_zones (user_id, timezone);

-- +goose Down
DROP TABLE world_clock_zones;
