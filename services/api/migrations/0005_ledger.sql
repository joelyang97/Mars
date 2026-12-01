-- +goose Up
CREATE TABLE ledger_books (
    id         uuid        PRIMARY KEY,
    user_id    uuid        NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ledger_accounts (
    id                    uuid        PRIMARY KEY,
    book_id               uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    name                  text        NOT NULL,
    preset                text        NOT NULL CHECK (preset IN (
        'cash', 'bank_card', 'alipay_balance', 'payment_balance', 'credit_card', 'huabei', 'jd_baitiao'
    )),
    opening_date          date        NOT NULL,
    opening_balance_minor bigint      NOT NULL CHECK (opening_balance_minor BETWEEN -9007199254740991 AND 9007199254740991),
    archived              boolean     NOT NULL DEFAULT false,
    created_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, id),
    CHECK (preset NOT IN ('credit_card', 'huabei', 'jd_baitiao') OR opening_balance_minor <= 0)
);

CREATE TABLE ledger_categories (
    id         uuid        PRIMARY KEY,
    book_id    uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    name       text        NOT NULL,
    kind       text        NOT NULL CHECK (kind IN ('income', 'expense')),
    archived   boolean     NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, id)
);

CREATE TABLE ledger_transactions (
    id           uuid        PRIMARY KEY,
    book_id      uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    account_id   uuid        NOT NULL,
    category_id  uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('income', 'expense')),
    day          date        NOT NULL,
    amount_minor bigint      NOT NULL CHECK (amount_minor BETWEEN 1 AND 9007199254740991),
    note         text        NOT NULL DEFAULT '',
    version      bigint      NOT NULL DEFAULT 1 CHECK (version BETWEEN 1 AND 9007199254740991),
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (book_id, account_id) REFERENCES ledger_accounts (book_id, id),
    FOREIGN KEY (book_id, category_id) REFERENCES ledger_categories (book_id, id)
);

CREATE INDEX ledger_transactions_by_day ON ledger_transactions (book_id, day DESC, created_at DESC, id DESC);
CREATE INDEX ledger_transactions_by_account ON ledger_transactions (book_id, account_id, day);
CREATE INDEX ledger_transactions_by_category ON ledger_transactions (book_id, category_id, day);

CREATE TABLE ledger_transaction_operations (
    book_id      uuid  NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    operation_id uuid  NOT NULL,
    request_hash bytea NOT NULL,
    response     jsonb NOT NULL,
    PRIMARY KEY (book_id, operation_id)
);

-- +goose Down
DROP TABLE ledger_transaction_operations;
DROP TABLE ledger_transactions;
DROP TABLE ledger_categories;
DROP TABLE ledger_accounts;
DROP TABLE ledger_books;
