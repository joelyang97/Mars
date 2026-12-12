-- +goose Up
ALTER TABLE ledger_transactions
    ADD COLUMN import_references jsonb NOT NULL DEFAULT '{}';

CREATE INDEX ledger_transaction_import_references_idx
    ON ledger_transactions USING gin (import_references);

-- +goose Down
DROP INDEX ledger_transaction_import_references_idx;
ALTER TABLE ledger_transactions DROP COLUMN import_references;
