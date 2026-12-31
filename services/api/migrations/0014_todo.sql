-- +goose Up

-- 1. 用户自定义标签
CREATE TABLE todo_tags (
    id         uuid        PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text        NOT NULL,
    color      text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX todo_tags_user_lower_name_uidx
    ON todo_tags (user_id, lower(name));

-- 2. 待办主表（单次待办 + 周期规则）
CREATE TABLE todo_items (
    id                  uuid        PRIMARY KEY,
    user_id             uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind                text        NOT NULL CHECK (kind IN ('once', 'recurring')),
    title               text        NOT NULL,
    note                text        NOT NULL DEFAULT '',

    -- 单次待办字段（kind = 'once'）
    due_date            date,
    status              text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'completed')),
    completed_at        timestamptz,

    -- 周期规则字段（kind = 'recurring'）
    is_active           boolean     NOT NULL DEFAULT true,
    start_date          date,
    active_from         date,
    end_date            date,
    recurrence_type     text        CHECK (
        recurrence_type IS NULL OR recurrence_type IN (
            'daily',
            'weekly',
            'monthly_day',
            'monthly_last_day',
            'yearly',
            'lunar_monthly_day',
            'lunar_monthly_last_day',
            'lunar_yearly',
            'lunar_yearly_last_day'
        )
    ),
    recurrence_interval integer     CHECK (recurrence_interval IS NULL OR recurrence_interval BETWEEN 1 AND 365),
    recurrence_weekdays smallint[],
    recurrence_month    smallint    CHECK (recurrence_month IS NULL OR recurrence_month BETWEEN 1 AND 12),
    recurrence_day      smallint    CHECK (recurrence_day IS NULL OR recurrence_day BETWEEN 1 AND 31),

    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT todo_items_kind_fields_check CHECK (
        (kind = 'once' AND recurrence_type IS NULL AND start_date IS NULL AND active_from IS NULL AND end_date IS NULL)
        OR
        (kind = 'recurring' AND recurrence_type IS NOT NULL AND start_date IS NOT NULL AND active_from IS NOT NULL AND due_date IS NULL)
    )
);

CREATE INDEX todo_items_user_kind_due_idx ON todo_items (user_id, kind, due_date);
CREATE INDEX todo_items_user_status_completed_idx ON todo_items (user_id, status, completed_at DESC);

-- 3. 待办与标签多对多关联
CREATE TABLE todo_item_tags (
    item_id uuid NOT NULL REFERENCES todo_items (id) ON DELETE CASCADE,
    tag_id  uuid NOT NULL REFERENCES todo_tags (id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, tag_id)
);

CREATE INDEX todo_item_tags_tag_idx ON todo_item_tags (tag_id);

-- 4. 周期任务按期实例覆盖/历史记录
CREATE TABLE todo_occurrences (
    id             uuid        PRIMARY KEY,
    item_id        uuid        NOT NULL REFERENCES todo_items (id) ON DELETE CASCADE,
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    scheduled_date date        NOT NULL,
    effective_date date        NOT NULL,
    status         text        NOT NULL CHECK (status IN ('pending', 'completed', 'skipped')),
    completed_at   timestamptz,
    title_snapshot text        NOT NULL DEFAULT '',
    note_snapshot  text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, scheduled_date)
);

CREATE INDEX todo_occurrences_user_effective_idx ON todo_occurrences (user_id, effective_date);
CREATE INDEX todo_occurrences_user_status_completed_idx ON todo_occurrences (user_id, status, completed_at DESC);

-- 将历史 calendar_events 迁移为单次带日期 TODO：
-- 早于当前 Asia/Shanghai 日期的事件默认标记为 completed，今天及未来为 pending
INSERT INTO todo_items (
    id, user_id, kind, title, note,
    due_date, status, completed_at,
    created_at, updated_at
)
SELECT
    id,
    user_id,
    'once',
    title,
    note,
    event_date,
    CASE
        WHEN event_date < (now() AT TIME ZONE 'Asia/Shanghai')::date THEN 'completed'
        ELSE 'pending'
    END,
    CASE
        WHEN event_date < (now() AT TIME ZONE 'Asia/Shanghai')::date THEN created_at
        ELSE NULL
    END,
    created_at,
    created_at
FROM calendar_events;

DROP TABLE calendar_events;

-- +goose Down
CREATE TABLE calendar_events (
    id         uuid        PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title      text        NOT NULL,
    note       text        NOT NULL DEFAULT '',
    event_date date        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX calendar_events_user_date_idx ON calendar_events (user_id, event_date);

INSERT INTO calendar_events (id, user_id, title, note, event_date, created_at)
SELECT id, user_id, title, note, due_date, created_at
FROM todo_items
WHERE kind = 'once' AND due_date IS NOT NULL;

DROP TABLE todo_occurrences;
DROP TABLE todo_item_tags;
DROP TABLE todo_items;
DROP TABLE todo_tags;
