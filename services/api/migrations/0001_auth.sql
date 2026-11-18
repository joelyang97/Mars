-- +goose Up
CREATE TABLE users (
    id            uuid PRIMARY KEY,
    email         text        NOT NULL,
    password_hash text        NOT NULL,
    display_name  text        NOT NULL DEFAULT '',
    role          text        NOT NULL DEFAULT 'owner'
                  CHECK (role IN ('owner', 'editor')),
    totp_secret   text,
    disabled_at   timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- 用函数索引代替 citext，少一个扩展依赖；大小写不敏感的唯一性由它保证
CREATE UNIQUE INDEX users_email_lower_uniq ON users (lower(email));

CREATE TABLE sessions (
    token_hash          bytea       PRIMARY KEY,
    user_id             uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at          timestamptz NOT NULL DEFAULT now(),
    last_seen_at        timestamptz NOT NULL DEFAULT now(),
    idle_expires_at     timestamptz NOT NULL,
    absolute_expires_at timestamptz NOT NULL,
    ip                  inet,
    user_agent          text,
    revoked_at          timestamptz
);

CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expire_idx ON sessions (idle_expires_at) WHERE revoked_at IS NULL;

-- +goose Down
DROP TABLE sessions;
DROP TABLE users;
