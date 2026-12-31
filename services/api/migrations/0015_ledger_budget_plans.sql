-- +goose Up
CREATE TABLE ledger_budget_plans (
    id           uuid        PRIMARY KEY,
    book_id      uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    month        date        NOT NULL CHECK (EXTRACT(DAY FROM month) = 1),
    category_id  uuid        NOT NULL,
    amount_minor bigint      NOT NULL CHECK (amount_minor BETWEEN 0 AND 9007199254740991),
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, month, category_id),
    FOREIGN KEY (book_id, category_id) REFERENCES ledger_categories (book_id, id)
);

CREATE INDEX ledger_budget_plans_by_book_month
    ON ledger_budget_plans (book_id, month, category_id);

-- +goose Down
DROP TABLE ledger_budget_plans;
