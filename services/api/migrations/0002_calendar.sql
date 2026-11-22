-- +goose Up
CREATE TABLE calendar_events (
    id         uuid        PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title      text        NOT NULL,
    note       text        NOT NULL DEFAULT '',
    event_date date        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- 月份视图按 (用户, 日期区间) 一次取全，索引跟着走
CREATE INDEX calendar_events_user_date_idx ON calendar_events (user_id, event_date);

-- +goose Down
DROP TABLE calendar_events;
