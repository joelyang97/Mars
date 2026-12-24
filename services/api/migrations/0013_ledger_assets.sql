-- +goose Up
ALTER TABLE ledger_accounts
    ADD COLUMN institution text NOT NULL DEFAULT '';

CREATE TABLE ledger_fx_rates (
    id          uuid        PRIMARY KEY,
    book_id     uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    currency    text        NOT NULL CHECK (currency IN ('USD', 'EUR', 'JPY', 'HKD')),
    rate_date   date        NOT NULL,
    auto_rate   text        NOT NULL DEFAULT '',
    auto_source text        NOT NULL DEFAULT '',
    manual_rate text        NOT NULL DEFAULT '',
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (book_id, currency, rate_date)
);

CREATE INDEX ledger_fx_rates_lookup ON ledger_fx_rates (book_id, currency, rate_date DESC);

CREATE TABLE ledger_loans (
    id                      uuid        PRIMARY KEY,
    book_id                 uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    name                    text        NOT NULL,
    institution             text        NOT NULL DEFAULT '',
    currency                text        NOT NULL DEFAULT 'CNY' CHECK (currency IN ('CNY', 'USD', 'EUR', 'JPY', 'HKD')),
    mode                    text        NOT NULL CHECK (mode IN ('auto', 'manual')),
    repayment_method        text        NOT NULL DEFAULT 'equal_installment' CHECK (repayment_method IN ('equal_installment', 'equal_principal')),
    start_date              date        NOT NULL,
    initial_principal_minor bigint      NOT NULL CHECK (initial_principal_minor BETWEEN 0 AND 9007199254740991),
    annual_rate             text        NOT NULL DEFAULT '0',
    total_periods           integer     NOT NULL DEFAULT 0 CHECK (total_periods >= 0),
    next_due_date           date,
    category_id             uuid,
    archived                boolean     NOT NULL DEFAULT false,
    created_at              timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, id),
    FOREIGN KEY (book_id, category_id) REFERENCES ledger_categories (book_id, id)
);

CREATE TABLE ledger_loan_repayments (
    id              uuid        PRIMARY KEY,
    book_id         uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    loan_id         uuid        NOT NULL,
    day             date        NOT NULL,
    period_no       integer     NOT NULL DEFAULT 0 CHECK (period_no >= 0),
    is_prepayment   boolean     NOT NULL DEFAULT false,
    principal_minor bigint      NOT NULL CHECK (principal_minor BETWEEN 0 AND 9007199254740991),
    interest_minor  bigint      NOT NULL CHECK (interest_minor BETWEEN 0 AND 9007199254740991),
    total_minor     bigint      NOT NULL CHECK (total_minor BETWEEN 1 AND 9007199254740991 AND total_minor = principal_minor + interest_minor),
    account_id      uuid,
    category_id     uuid,
    transaction_id  uuid,
    note            text        NOT NULL DEFAULT '',
    needs_review    boolean     NOT NULL DEFAULT false,
    created_at      timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (book_id, loan_id) REFERENCES ledger_loans (book_id, id) ON DELETE CASCADE,
    FOREIGN KEY (book_id, account_id) REFERENCES ledger_accounts (book_id, id),
    FOREIGN KEY (book_id, category_id) REFERENCES ledger_categories (book_id, id),
    FOREIGN KEY (book_id, transaction_id) REFERENCES ledger_transactions (book_id, id) ON DELETE RESTRICT
);

CREATE INDEX ledger_loan_repayments_by_loan ON ledger_loan_repayments (book_id, loan_id, day, created_at);

CREATE TABLE ledger_loan_adjustments (
    id                    uuid        PRIMARY KEY,
    book_id               uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    loan_id               uuid        NOT NULL,
    effective_date        date        NOT NULL,
    kind                  text        NOT NULL CHECK (kind IN ('prepayment', 'rate_change')),
    strategy              text        NOT NULL DEFAULT '' CHECK (strategy IN ('', 'reduce_payment', 'shorten_term')),
    new_annual_rate       text        NOT NULL DEFAULT '',
    new_remaining_periods integer     NOT NULL DEFAULT 0 CHECK (new_remaining_periods >= 0),
    prepayment_minor      bigint      NOT NULL DEFAULT 0 CHECK (prepayment_minor BETWEEN 0 AND 9007199254740991),
    note                  text        NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (book_id, loan_id) REFERENCES ledger_loans (book_id, id) ON DELETE CASCADE
);

CREATE TABLE ledger_receivables (
    id                 uuid        PRIMARY KEY,
    book_id            uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    counterparty       text        NOT NULL,
    kind               text        NOT NULL CHECK (kind IN ('loan_out', 'deposit', 'advance')),
    currency           text        NOT NULL DEFAULT 'CNY' CHECK (currency IN ('CNY', 'USD', 'EUR', 'JPY', 'HKD')),
    principal_minor    bigint      NOT NULL CHECK (principal_minor BETWEEN 1 AND 9007199254740991),
    start_date         date        NOT NULL,
    due_date           date,
    is_opening         boolean     NOT NULL DEFAULT false,
    account_id         uuid,
    budget_category_id uuid,
    transaction_id     uuid,
    note               text        NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, id),
    FOREIGN KEY (book_id, account_id) REFERENCES ledger_accounts (book_id, id),
    FOREIGN KEY (book_id, budget_category_id) REFERENCES ledger_categories (book_id, id),
    FOREIGN KEY (book_id, transaction_id) REFERENCES ledger_transactions (book_id, id) ON DELETE RESTRICT
);

CREATE TABLE ledger_receivable_events (
    id               uuid        PRIMARY KEY,
    book_id          uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    receivable_id    uuid        NOT NULL,
    kind             text        NOT NULL CHECK (kind IN ('collect', 'writeoff', 'recover')),
    day              date        NOT NULL,
    amount_minor     bigint      NOT NULL CHECK (amount_minor BETWEEN 1 AND 9007199254740991),
    account_id       uuid,
    loss_category_id uuid,
    transaction_id   uuid,
    note             text        NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (book_id, receivable_id) REFERENCES ledger_receivables (book_id, id) ON DELETE CASCADE,
    FOREIGN KEY (book_id, account_id) REFERENCES ledger_accounts (book_id, id),
    FOREIGN KEY (book_id, loss_category_id) REFERENCES ledger_categories (book_id, id),
    FOREIGN KEY (book_id, transaction_id) REFERENCES ledger_transactions (book_id, id) ON DELETE RESTRICT
);

CREATE INDEX ledger_receivable_events_by_rec ON ledger_receivable_events (book_id, receivable_id, day, created_at);

CREATE TABLE ledger_tx_business_links (
    id              uuid        PRIMARY KEY,
    book_id         uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    transaction_id  uuid        NOT NULL,
    business_type   text        NOT NULL CHECK (business_type IN (
        'loan_repayment', 'receivable_create', 'receivable_collect',
        'investment_transfer_in', 'investment_transfer_out',
        'physical_purchase', 'physical_disposal'
    )),
    business_id     uuid        NOT NULL,
    original_kind   text        NOT NULL DEFAULT '',
    original_cat_id uuid,
    linked_amount   bigint      NOT NULL CHECK (linked_amount BETWEEN 1 AND 9007199254740991),
    created_at      timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, transaction_id),
    FOREIGN KEY (book_id, transaction_id) REFERENCES ledger_transactions (book_id, id) ON DELETE CASCADE
);

CREATE TABLE ledger_investment_accounts (
    id                  uuid        PRIMARY KEY,
    book_id             uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    name                text        NOT NULL,
    institution         text        NOT NULL DEFAULT '',
    mode                text        NOT NULL CHECK (mode IN ('simple', 'detailed')),
    currency            text        NOT NULL DEFAULT 'CNY' CHECK (currency IN ('CNY', 'USD', 'EUR', 'JPY', 'HKD')),
    opening_date        date        NOT NULL,
    opening_cash_minor  bigint      NOT NULL DEFAULT 0 CHECK (opening_cash_minor BETWEEN 0 AND 9007199254740991),
    liquid_within_30d   boolean     NOT NULL DEFAULT false,
    archived            boolean     NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, id)
);

CREATE TABLE ledger_investment_valuations (
    id                    uuid        PRIMARY KEY,
    book_id               uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    account_id            uuid        NOT NULL,
    valuation_date        date        NOT NULL,
    value_minor           bigint      NOT NULL CHECK (value_minor BETWEEN 0 AND 9007199254740991),
    included_transfer_ids text[]      NOT NULL DEFAULT '{}'::text[],
    note                  text        NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (book_id, account_id) REFERENCES ledger_investment_accounts (book_id, id) ON DELETE CASCADE
);

CREATE INDEX ledger_investment_valuations_lookup ON ledger_investment_valuations (book_id, account_id, valuation_date DESC, created_at DESC);

CREATE TABLE ledger_investment_transfers (
    id                    uuid        PRIMARY KEY,
    book_id               uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    investment_account_id uuid        NOT NULL,
    direction             text        NOT NULL CHECK (direction IN ('in', 'out')),
    day                   date        NOT NULL,
    amount_minor          bigint      NOT NULL CHECK (amount_minor BETWEEN 1 AND 9007199254740991),
    bank_account_id       uuid,
    transaction_id        uuid,
    note                  text        NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (book_id, investment_account_id) REFERENCES ledger_investment_accounts (book_id, id) ON DELETE CASCADE,
    FOREIGN KEY (book_id, bank_account_id) REFERENCES ledger_accounts (book_id, id),
    FOREIGN KEY (book_id, transaction_id) REFERENCES ledger_transactions (book_id, id) ON DELETE RESTRICT
);

CREATE INDEX ledger_investment_transfers_by_acc ON ledger_investment_transfers (book_id, investment_account_id, day, created_at);

CREATE TABLE ledger_investment_holdings (
    id          uuid        PRIMARY KEY,
    book_id     uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    account_id  uuid        NOT NULL,
    asset_class text        NOT NULL CHECK (asset_class IN (
        'cn_stock', 'hk_stock', 'us_stock', 'etf', 'mutual_fund',
        'bond', 'bank_wealth', 'time_deposit', 'gold', 'crypto'
    )),
    symbol      text        NOT NULL DEFAULT '',
    name        text        NOT NULL,
    market      text        NOT NULL DEFAULT '',
    share_class text        NOT NULL DEFAULT '',
    currency    text        NOT NULL DEFAULT 'CNY' CHECK (currency IN ('CNY', 'USD', 'EUR', 'JPY', 'HKD')),
    unit        text        NOT NULL DEFAULT '份',
    metadata    jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, id),
    FOREIGN KEY (book_id, account_id) REFERENCES ledger_investment_accounts (book_id, id) ON DELETE CASCADE
);

CREATE TABLE ledger_investment_trades (
    id           uuid        PRIMARY KEY,
    book_id      uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    holding_id   uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('buy', 'sell', 'dividend', 'split')),
    day          date        NOT NULL,
    quantity     text        NOT NULL DEFAULT '0',
    price        text        NOT NULL DEFAULT '0',
    amount_minor bigint      NOT NULL DEFAULT 0 CHECK (amount_minor BETWEEN 0 AND 9007199254740991),
    fee_minor    bigint      NOT NULL DEFAULT 0 CHECK (fee_minor BETWEEN 0 AND 9007199254740991),
    note         text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (book_id, holding_id) REFERENCES ledger_investment_holdings (book_id, id) ON DELETE CASCADE
);

CREATE INDEX ledger_investment_trades_by_holding ON ledger_investment_trades (book_id, holding_id, day, created_at);

CREATE TABLE ledger_investment_quotes (
    id           uuid        PRIMARY KEY,
    book_id      uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    holding_id   uuid        NOT NULL,
    quote_date   date        NOT NULL,
    auto_price   text        NOT NULL DEFAULT '',
    auto_source  text        NOT NULL DEFAULT '',
    manual_price text        NOT NULL DEFAULT '',
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (book_id, holding_id, quote_date),
    FOREIGN KEY (book_id, holding_id) REFERENCES ledger_investment_holdings (book_id, id) ON DELETE CASCADE
);

CREATE INDEX ledger_investment_quotes_lookup ON ledger_investment_quotes (book_id, holding_id, quote_date DESC);

CREATE TABLE ledger_physical_assets (
    id                      uuid        PRIMARY KEY,
    book_id                 uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    name                    text        NOT NULL,
    category                text        NOT NULL CHECK (category IN ('property', 'vehicle', 'electronics', 'valuables', 'other')),
    currency                text        NOT NULL DEFAULT 'CNY' CHECK (currency IN ('CNY', 'USD', 'EUR', 'JPY', 'HKD')),
    acquisition_mode        text        NOT NULL DEFAULT 'opening' CHECK (acquisition_mode IN ('opening', 'purchase')),
    acquired_date           date        NOT NULL,
    ownership_ratio_bps     integer     NOT NULL DEFAULT 10000 CHECK (ownership_ratio_bps BETWEEN 1 AND 10000),
    valuation_mode          text        NOT NULL CHECK (valuation_mode IN ('manual', 'depreciation')),
    initial_value_minor     bigint      NOT NULL CHECK (initial_value_minor BETWEEN 0 AND 9007199254740991),
    residual_value_minor    bigint      NOT NULL DEFAULT 0 CHECK (residual_value_minor BETWEEN 0 AND 9007199254740991),
    depreciation_months     integer     NOT NULL DEFAULT 0 CHECK (depreciation_months >= 0),
    linked_loan_id          uuid,
    purchase_account_id     uuid,
    purchase_tx_id          uuid,
    disposal_kind           text        NOT NULL DEFAULT '' CHECK (disposal_kind IN ('', 'sold', 'scrapped', 'gifted', 'lost')),
    disposal_date           date,
    disposal_proceeds_minor bigint      NOT NULL DEFAULT 0 CHECK (disposal_proceeds_minor BETWEEN 0 AND 9007199254740991),
    disposal_fee_minor      bigint      NOT NULL DEFAULT 0 CHECK (disposal_fee_minor BETWEEN 0 AND 9007199254740991),
    disposal_account_id     uuid,
    disposal_tx_id          uuid,
    note                    text        NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (book_id, id),
    FOREIGN KEY (book_id, linked_loan_id) REFERENCES ledger_loans (book_id, id) ON DELETE SET NULL,
    FOREIGN KEY (book_id, purchase_account_id) REFERENCES ledger_accounts (book_id, id),
    FOREIGN KEY (book_id, purchase_tx_id) REFERENCES ledger_transactions (book_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (book_id, disposal_account_id) REFERENCES ledger_accounts (book_id, id),
    FOREIGN KEY (book_id, disposal_tx_id) REFERENCES ledger_transactions (book_id, id) ON DELETE RESTRICT
);

CREATE TABLE ledger_physical_valuations (
    id                   uuid        PRIMARY KEY,
    book_id              uuid        NOT NULL REFERENCES ledger_books (id) ON DELETE CASCADE,
    asset_id             uuid        NOT NULL,
    valuation_date       date        NOT NULL,
    value_minor          bigint      NOT NULL CHECK (value_minor BETWEEN 0 AND 9007199254740991),
    residual_value_minor bigint,
    remaining_months     integer,
    source               text        NOT NULL DEFAULT 'manual',
    note                 text        NOT NULL DEFAULT '',
    created_at           timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (book_id, asset_id) REFERENCES ledger_physical_assets (book_id, id) ON DELETE CASCADE
);

CREATE INDEX ledger_physical_valuations_lookup ON ledger_physical_valuations (book_id, asset_id, valuation_date DESC, created_at DESC);

-- +goose Down
DROP TABLE ledger_physical_valuations;
DROP TABLE ledger_physical_assets;
DROP TABLE ledger_investment_quotes;
DROP TABLE ledger_investment_trades;
DROP TABLE ledger_investment_holdings;
DROP TABLE ledger_investment_transfers;
DROP TABLE ledger_investment_valuations;
DROP TABLE ledger_investment_accounts;
DROP TABLE ledger_tx_business_links;
DROP TABLE ledger_receivable_events;
DROP TABLE ledger_receivables;
DROP TABLE ledger_loan_adjustments;
DROP TABLE ledger_loan_repayments;
DROP TABLE ledger_loans;
DROP TABLE ledger_fx_rates;
ALTER TABLE ledger_accounts DROP COLUMN institution;
