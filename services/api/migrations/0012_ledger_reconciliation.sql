-- +goose Up
CREATE TABLE ledger_reconciliations (
    id                      uuid        PRIMARY KEY,
    book_id                 uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    batch_id                uuid,
    account_id              uuid        NOT NULL,
    source                  text        NOT NULL DEFAULT '' CHECK (char_length(source) <= 64),
    scope                   text        NOT NULL CHECK (scope IN ('full', 'partial')),
    start_date              date        NOT NULL,
    end_date                date        NOT NULL,
    book_balance_minor      bigint      NOT NULL CHECK (book_balance_minor BETWEEN -9007199254740991 AND 9007199254740991),
    statement_balance_minor bigint      CHECK (statement_balance_minor IS NULL OR statement_balance_minor BETWEEN -9007199254740991 AND 9007199254740991),
    difference_minor        bigint      NOT NULL DEFAULT 0 CHECK (difference_minor BETWEEN -9007199254740991 AND 9007199254740991),
    matched_count           integer     NOT NULL DEFAULT 0 CHECK (matched_count >= 0),
    created_count           integer     NOT NULL DEFAULT 0 CHECK (created_count >= 0),
    updated_count           integer     NOT NULL DEFAULT 0 CHECK (updated_count >= 0),
    deleted_count           integer     NOT NULL DEFAULT 0 CHECK (deleted_count >= 0),
    linked_count            integer     NOT NULL DEFAULT 0 CHECK (linked_count >= 0),
    kept_extra_count        integer     NOT NULL DEFAULT 0 CHECK (kept_extra_count >= 0),
    note                    text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    created_at              timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (start_date <= end_date),
    UNIQUE (book_id, id),
    FOREIGN KEY (book_id, account_id) REFERENCES ledger_accounts (book_id, id) ON DELETE CASCADE
);

CREATE INDEX ledger_reconciliations_by_account
    ON ledger_reconciliations (book_id, account_id, end_date DESC, created_at DESC, id DESC);

CREATE INDEX ledger_reconciliations_by_book
    ON ledger_reconciliations (book_id, created_at DESC, id DESC);

CREATE TABLE ledger_transaction_reconciliations (
    book_id           uuid        NOT NULL,
    transaction_id    uuid        NOT NULL,
    account_id        uuid        NOT NULL,
    reconciliation_id uuid        NOT NULL,
    reconciled_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (book_id, transaction_id, account_id),
    FOREIGN KEY (book_id, transaction_id) REFERENCES ledger_transactions (book_id, id) ON DELETE CASCADE,
    FOREIGN KEY (book_id, account_id) REFERENCES ledger_accounts (book_id, id) ON DELETE CASCADE,
    FOREIGN KEY (book_id, reconciliation_id) REFERENCES ledger_reconciliations (book_id, id) ON DELETE CASCADE
);

CREATE INDEX ledger_tx_reconciliations_by_recon
    ON ledger_transaction_reconciliations (book_id, reconciliation_id);

-- +goose Down
DROP TABLE ledger_transaction_reconciliations;
DROP TABLE ledger_reconciliations;
