-- +goose Up
CREATE TABLE ledger_budget_movements (
    id               uuid        PRIMARY KEY,
    book_id          uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    operation_id     uuid        NOT NULL,
    request_hash     bytea       NOT NULL,
    month            date        NOT NULL CHECK (EXTRACT(DAY FROM month) = 1),
    kind             text        NOT NULL,
    amount_minor     bigint      NOT NULL CHECK (amount_minor BETWEEN 1 AND 9007199254740991),
    from_category_id uuid,
    to_category_id   uuid,
    created_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, operation_id),
    FOREIGN KEY (book_id, from_category_id) REFERENCES ledger_categories (book_id, id),
    FOREIGN KEY (book_id, to_category_id) REFERENCES ledger_categories (book_id, id),
    CHECK (
        (kind IN ('allocate', 'cover_overspending') AND from_category_id IS NULL AND to_category_id IS NOT NULL)
        OR (kind = 'return' AND from_category_id IS NOT NULL AND to_category_id IS NULL)
        OR (kind = 'move' AND from_category_id IS NOT NULL AND to_category_id IS NOT NULL AND from_category_id <> to_category_id)
    )
);

CREATE INDEX ledger_budget_movements_by_month ON ledger_budget_movements (book_id, month, created_at, id);

-- +goose Down
DROP TABLE ledger_budget_movements;
