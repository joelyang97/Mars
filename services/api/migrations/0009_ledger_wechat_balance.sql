-- +goose Up
ALTER TABLE ledger_accounts
    DROP CONSTRAINT ledger_accounts_preset_check,
    ADD CONSTRAINT ledger_accounts_preset_check CHECK (preset IN (
        'cash', 'bank_card', 'alipay_balance', 'wechat_balance', 'payment_balance',
        'credit_card', 'huabei', 'jd_baitiao', 'personal_debt'
    ));

-- +goose Down
-- 有微信账户时，旧版本的约束会阻止回退，保留已录入的数据。
ALTER TABLE ledger_accounts
    DROP CONSTRAINT ledger_accounts_preset_check,
    ADD CONSTRAINT ledger_accounts_preset_check CHECK (preset IN (
        'cash', 'bank_card', 'alipay_balance', 'payment_balance',
        'credit_card', 'huabei', 'jd_baitiao', 'personal_debt'
    ));
