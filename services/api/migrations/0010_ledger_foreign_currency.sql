-- +goose Up
ALTER TABLE ledger_accounts
    ADD COLUMN currency text NOT NULL DEFAULT 'CNY',
    ADD CONSTRAINT ledger_accounts_currency_check CHECK (
        currency = 'CNY' OR (preset = 'credit_card' AND currency IN ('USD', 'EUR', 'JPY'))
    );

ALTER TABLE ledger_transactions
    ADD COLUMN currency text NOT NULL DEFAULT 'CNY',
    ADD COLUMN exchange_rate text NOT NULL DEFAULT '',
    ADD COLUMN debit_amount_minor bigint NOT NULL DEFAULT 0,
    ADD CONSTRAINT ledger_transactions_currency_check CHECK (currency IN ('CNY', 'USD', 'EUR', 'JPY')),
    ADD CONSTRAINT ledger_transactions_exchange_check CHECK (
        (exchange_rate = '' AND debit_amount_minor = 0 AND (kind <> 'transfer' OR currency = 'CNY'))
        OR (kind = 'transfer' AND currency <> 'CNY'
            AND exchange_rate ~ '^[0-9]{1,8}(\.[0-9]{1,8})?$'
            AND debit_amount_minor BETWEEN 1 AND 9007199254740991)
    );

-- +goose Down
-- 存在原币账户或流水时阻止回退，避免把外币误读成人民币。
ALTER TABLE ledger_accounts ADD CONSTRAINT ledger_accounts_cny_only CHECK (currency = 'CNY');
ALTER TABLE ledger_transactions ADD CONSTRAINT ledger_transactions_cny_only CHECK (currency = 'CNY');
ALTER TABLE ledger_transactions DROP COLUMN currency, DROP COLUMN exchange_rate, DROP COLUMN debit_amount_minor;
ALTER TABLE ledger_accounts DROP COLUMN currency;
