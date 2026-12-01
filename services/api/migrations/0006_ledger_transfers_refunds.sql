-- +goose Up
ALTER TABLE ledger_transactions
    ALTER COLUMN account_id DROP NOT NULL,
    ALTER COLUMN category_id DROP NOT NULL,
    ADD COLUMN from_account_id uuid,
    ADD COLUMN to_account_id uuid,
    ADD COLUMN original_expense_id uuid,
    DROP CONSTRAINT ledger_transactions_kind_check,
    ADD CONSTRAINT ledger_transactions_book_id_id_key UNIQUE (book_id, id),
    ADD CONSTRAINT ledger_transactions_from_account_fk FOREIGN KEY (book_id, from_account_id)
        REFERENCES ledger_accounts (book_id, id),
    ADD CONSTRAINT ledger_transactions_to_account_fk FOREIGN KEY (book_id, to_account_id)
        REFERENCES ledger_accounts (book_id, id),
    ADD CONSTRAINT ledger_transactions_original_expense_fk FOREIGN KEY (book_id, original_expense_id)
        REFERENCES ledger_transactions (book_id, id),
    ADD CONSTRAINT ledger_transactions_shape_check CHECK (
        (kind IN ('income', 'expense') AND account_id IS NOT NULL AND category_id IS NOT NULL
            AND from_account_id IS NULL AND to_account_id IS NULL AND original_expense_id IS NULL)
        OR (kind = 'transfer' AND from_account_id IS NOT NULL AND to_account_id IS NOT NULL
            AND from_account_id <> to_account_id AND account_id IS NULL AND category_id IS NULL
            AND original_expense_id IS NULL)
        OR (kind = 'refund' AND account_id IS NOT NULL AND original_expense_id IS NOT NULL
            AND original_expense_id <> id AND category_id IS NULL AND from_account_id IS NULL AND to_account_id IS NULL)
    );

CREATE INDEX ledger_transactions_by_transfer_from ON ledger_transactions (book_id, from_account_id, day)
    WHERE from_account_id IS NOT NULL;
CREATE INDEX ledger_transactions_by_transfer_to ON ledger_transactions (book_id, to_account_id, day)
    WHERE to_account_id IS NOT NULL;
CREATE INDEX ledger_transactions_by_original_expense ON ledger_transactions (book_id, original_expense_id)
    WHERE original_expense_id IS NOT NULL;

-- +goose Down
-- 有转账或退款时，旧版本的约束会阻止回退，保留已录入的数据。
ALTER TABLE ledger_transactions
    ADD CONSTRAINT ledger_transactions_kind_check CHECK (kind IN ('income', 'expense')),
    ALTER COLUMN account_id SET NOT NULL,
    ALTER COLUMN category_id SET NOT NULL,
    DROP CONSTRAINT ledger_transactions_shape_check,
    DROP CONSTRAINT ledger_transactions_original_expense_fk,
    DROP CONSTRAINT ledger_transactions_book_id_id_key,
    DROP COLUMN from_account_id,
    DROP COLUMN to_account_id,
    DROP COLUMN original_expense_id;
