-- +goose Up
ALTER TABLE ledger_accounts
    DROP CONSTRAINT ledger_accounts_preset_check,
    DROP CONSTRAINT ledger_accounts_check,
    ADD CONSTRAINT ledger_accounts_preset_check CHECK (preset IN (
        'cash', 'bank_card', 'alipay_balance', 'payment_balance', 'credit_card', 'huabei', 'jd_baitiao', 'personal_debt'
    )),
    ADD CONSTRAINT ledger_accounts_check
        CHECK (preset NOT IN ('credit_card', 'huabei', 'jd_baitiao', 'personal_debt') OR opening_balance_minor <= 0);

-- +goose Down
-- 有个人欠账账户时，旧版本的约束会阻止回退，保留已录入的数据。
ALTER TABLE ledger_accounts
    DROP CONSTRAINT ledger_accounts_preset_check,
    DROP CONSTRAINT ledger_accounts_check,
    ADD CONSTRAINT ledger_accounts_preset_check CHECK (preset IN (
        'cash', 'bank_card', 'alipay_balance', 'payment_balance', 'credit_card', 'huabei', 'jd_baitiao'
    )),
    ADD CONSTRAINT ledger_accounts_check
        CHECK (preset NOT IN ('credit_card', 'huabei', 'jd_baitiao') OR opening_balance_minor <= 0);
