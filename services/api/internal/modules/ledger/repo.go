package ledger

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("ledger: 未找到")

type Repo struct{ pool *pgxpool.Pool }

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

func rowError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (r *Repo) begin(ctx context.Context, readOnly bool) (pgx.Tx, error) {
	if readOnly {
		return r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	}
	return r.pool.Begin(ctx)
}

func findBook(ctx context.Context, tx pgx.Tx, userID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM ledger_books WHERE user_id = $1::uuid`, userID).Scan(&id)
	return id, rowError(err)
}

func lockBook(ctx context.Context, tx pgx.Tx, userID, newID string) (id string, created bool, err error) {
	tag, err := tx.Exec(ctx, `INSERT INTO ledger_books (id, user_id) VALUES ($1::uuid, $2::uuid)
		ON CONFLICT (user_id) DO NOTHING`, newID, userID)
	if err != nil {
		return "", false, err
	}
	err = tx.QueryRow(ctx, `SELECT id::text FROM ledger_books WHERE user_id = $1::uuid FOR UPDATE`, userID).Scan(&id)
	return id, tag.RowsAffected() == 1, rowError(err)
}

const accountTransactionMatch = `(t.account_id = a.id OR t.from_account_id = a.id OR t.to_account_id = a.id)`

const accountDelta = `SELECT sum(CASE
	WHEN t.from_account_id = a.id THEN -COALESCE(NULLIF(t.debit_amount_minor, 0), t.amount_minor)
	WHEN t.kind = 'expense' THEN -t.amount_minor ELSE t.amount_minor END)
	FROM ledger_transactions t WHERE t.book_id = a.book_id AND ` + accountTransactionMatch

const accountColumns = `
	a.id::text, a.name, a.preset, a.currency, a.institution, to_char(a.opening_date, 'YYYY-MM-DD'), a.opening_balance_minor, a.archived,
	(a.opening_balance_minor + COALESCE((` + accountDelta + `), 0))::bigint,
	(SELECT to_char(max(r.end_date), 'YYYY-MM-DD') FROM ledger_reconciliations r
		WHERE r.book_id = a.book_id AND r.account_id = a.id AND r.scope = 'full')`

func scanAccount(row pgx.Row) (Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.Name, &a.Preset, &a.Currency, &a.Institution, &a.OpeningDate, &a.OpeningAmountMinor, &a.Archived, &a.BalanceMinor, &a.LastReconciledDate)
	a.Kind = accountKind(a.Preset)
	if a.Kind == "credit" {
		a.OpeningAmountMinor = -a.OpeningAmountMinor
	}
	return a, rowError(err)
}

func accountsForBook(ctx context.Context, tx pgx.Tx, bookID string) ([]Account, error) {
	rows, err := tx.Query(ctx, `SELECT `+accountColumns+`
		FROM ledger_accounts a WHERE a.book_id = $1::uuid ORDER BY a.created_at, a.id`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := make([]Account, 0)
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

func findAccount(ctx context.Context, tx pgx.Tx, bookID, id string) (Account, error) {
	return scanAccount(tx.QueryRow(ctx, `SELECT `+accountColumns+`
		FROM ledger_accounts a WHERE a.book_id = $1::uuid AND a.id = $2::uuid`, bookID, id))
}

func findAccountMetadata(ctx context.Context, tx pgx.Tx, bookID, id string) (Account, error) {
	var a Account
	err := tx.QueryRow(ctx, `SELECT id::text, preset, currency, to_char(opening_date, 'YYYY-MM-DD'), archived
		FROM ledger_accounts WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, id).
		Scan(&a.ID, &a.Preset, &a.Currency, &a.OpeningDate, &a.Archived)
	a.Kind = accountKind(a.Preset)
	return a, rowError(err)
}

func accountBalanceOn(ctx context.Context, tx pgx.Tx, bookID, id, day string) (*int64, error) {
	var balance *int64
	err := tx.QueryRow(ctx, `SELECT CASE WHEN balance BETWEEN -$4::bigint AND $4::bigint THEN balance::bigint END
		FROM (SELECT a.opening_balance_minor + COALESCE((`+accountDelta+` AND t.day <= $3::text::date), 0) AS balance
		FROM ledger_accounts a WHERE a.book_id = $1::uuid AND a.id = $2::uuid) AS account`,
		bookID, id, day, maxMinor).Scan(&balance)
	return balance, rowError(err)
}

func foreignDebtsOn(ctx context.Context, tx pgx.Tx, bookID, day string) (map[string]int64, error) {
	rows, err := tx.Query(ctx, `SELECT currency, CASE WHEN total <= $3::bigint THEN total::bigint END
		FROM (SELECT a.currency, sum(GREATEST(0, -(a.opening_balance_minor
			+ COALESCE((`+accountDelta+` AND t.day <= $2::text::date), 0)))) AS total
		FROM ledger_accounts a WHERE a.book_id = $1::uuid AND a.currency <> 'CNY' AND a.opening_date <= $2::text::date
		GROUP BY a.currency) AS debts WHERE total > 0`, bookID, day, maxMinor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	debts := make(map[string]int64)
	for rows.Next() {
		var currency string
		var debt *int64
		if err := rows.Scan(&currency, &debt); err != nil {
			return nil, err
		}
		if debt == nil {
			return nil, amountOutOfRange()
		}
		debts[currency] = *debt
	}
	return debts, rows.Err()
}

func insertAccount(ctx context.Context, tx pgx.Tx, bookID string, a Account, openingBalance int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_accounts (id, book_id, name, preset, opening_date, opening_balance_minor, currency, institution)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5::text::date, $6, $7, $8)`,
		a.ID, bookID, a.Name, a.Preset, a.OpeningDate, openingBalance, a.Currency, a.Institution)
	return err
}

func updateAccount(ctx context.Context, tx pgx.Tx, bookID string, a Account, openingBalance int64) error {
	_, err := tx.Exec(ctx, `UPDATE ledger_accounts SET name = $3, institution = $4, opening_date = $5::text::date, opening_balance_minor = $6, archived = $7
		WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, a.ID, a.Name, a.Institution, a.OpeningDate, openingBalance, a.Archived)
	return err
}

func transactionsBefore(ctx context.Context, tx pgx.Tx, bookID, accountID, day string) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger_transactions
		WHERE book_id = $1::uuid AND $2::uuid IN (account_id, from_account_id, to_account_id) AND day < $3::text::date)`,
		bookID, accountID, day).Scan(&exists)
	return exists, err
}

func categoriesForBook(ctx context.Context, tx pgx.Tx, bookID, kind string, includeArchived bool) ([]Category, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, name, kind, archived FROM ledger_categories
		WHERE book_id = $1::uuid AND ($2 = '' OR kind = $2) AND ($3 OR NOT archived) ORDER BY created_at, id`,
		bookID, kind, includeArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	categories := make([]Category, 0)
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		categories = append(categories, c)
	}
	return categories, rows.Err()
}

func scanCategory(row pgx.Row) (Category, error) {
	var c Category
	err := row.Scan(&c.ID, &c.Name, &c.Kind, &c.Archived)
	return c, rowError(err)
}

func findCategory(ctx context.Context, tx pgx.Tx, bookID, id string) (Category, error) {
	return scanCategory(tx.QueryRow(ctx, `SELECT id::text, name, kind, archived
		FROM ledger_categories WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, id))
}

func insertCategory(ctx context.Context, tx pgx.Tx, bookID string, c Category) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_categories (id, book_id, name, kind)
		VALUES ($1::uuid, $2::uuid, $3, $4)`, c.ID, bookID, c.Name, c.Kind)
	return err
}

func updateCategory(ctx context.Context, tx pgx.Tx, bookID string, c Category) (Category, error) {
	return scanCategory(tx.QueryRow(ctx, `UPDATE ledger_categories SET name = $3, archived = $4
		WHERE book_id = $1::uuid AND id = $2::uuid RETURNING id::text, name, kind, archived`,
		bookID, c.ID, c.Name, c.Archived))
}

const transactionCategory = `COALESCE(t.category_id, (SELECT original.category_id FROM ledger_transactions original
	WHERE original.book_id = t.book_id AND original.id = t.original_expense_id))`

const transactionColumns = `t.id::text, t.kind, to_char(t.day, 'YYYY-MM-DD'), t.amount_minor,
	COALESCE(t.account_id::text, ''), COALESCE(` + transactionCategory + `::text, ''), t.note, t.version, t.created_at,
	COALESCE(t.from_account_id::text, ''), COALESCE(t.to_account_id::text, ''), COALESCE(t.original_expense_id::text, ''),
	t.currency, t.exchange_rate, t.debit_amount_minor,
	COALESCE((SELECT array_agg(r.account_id::text ORDER BY r.reconciled_at, r.account_id)
		FROM ledger_transaction_reconciliations r WHERE r.book_id = t.book_id AND r.transaction_id = t.id), '{}'::text[])`

func scanTransaction(row pgx.Row) (Transaction, error) {
	var t Transaction
	err := row.Scan(&t.ID, &t.Kind, &t.Date, &t.AmountMinor, &t.AccountID, &t.CategoryID, &t.Note, &t.Version, &t.CreatedAt,
		&t.FromAccountID, &t.ToAccountID, &t.OriginalExpenseID, &t.Currency, &t.ExchangeRate, &t.DebitAmountMinor,
		&t.ReconciledAccountIDs)
	t.CreatedAt = t.CreatedAt.UTC()
	if len(t.ReconciledAccountIDs) == 0 {
		t.ReconciledAccountIDs = nil
	}
	return t, rowError(err)
}

func findTransaction(ctx context.Context, tx pgx.Tx, bookID, id string) (Transaction, error) {
	return scanTransaction(tx.QueryRow(ctx, `SELECT `+transactionColumns+`
		FROM ledger_transactions t WHERE t.book_id = $1::uuid AND t.id = $2::uuid`, bookID, id))
}

func insertTransaction(ctx context.Context, tx pgx.Tx, bookID string, in Transaction) (Transaction, error) {
	return scanTransaction(tx.QueryRow(ctx, `INSERT INTO ledger_transactions AS t
		(id, book_id, kind, day, amount_minor, account_id, category_id, note, from_account_id, to_account_id, original_expense_id,
			currency, exchange_rate, debit_amount_minor)
		VALUES ($1::uuid, $2::uuid, $3, $4::text::date, $5, NULLIF($6, '')::uuid, NULLIF($7, '')::uuid, $8,
			NULLIF($9, '')::uuid, NULLIF($10, '')::uuid, NULLIF($11, '')::uuid, $12, $13, $14)
		RETURNING `+transactionColumns, in.ID, bookID, in.Kind, in.Date, in.AmountMinor, in.AccountID, in.CategoryID,
		in.Note, in.FromAccountID, in.ToAccountID, in.OriginalExpenseID, in.Currency, in.ExchangeRate, in.DebitAmountMinor))
}

func updateTransaction(ctx context.Context, tx pgx.Tx, bookID string, in Transaction) (Transaction, error) {
	return scanTransaction(tx.QueryRow(ctx, `UPDATE ledger_transactions AS t
		SET day = $3::text::date, amount_minor = $4, account_id = NULLIF($5, '')::uuid,
			category_id = NULLIF($6, '')::uuid, note = $7, version = t.version + 1,
			from_account_id = NULLIF($8, '')::uuid, to_account_id = NULLIF($9, '')::uuid,
			currency = $10, exchange_rate = $11, debit_amount_minor = $12
		WHERE t.book_id = $1::uuid AND t.id = $2::uuid RETURNING `+transactionColumns,
		bookID, in.ID, in.Date, in.AmountMinor, in.AccountID, in.CategoryID, in.Note, in.FromAccountID, in.ToAccountID,
		in.Currency, in.ExchangeRate, in.DebitAmountMinor))
}

func deleteTransaction(ctx context.Context, tx pgx.Tx, bookID, id string) error {
	_, err := tx.Exec(ctx, `DELETE FROM ledger_transactions WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, id)
	return err
}

const filterTransactionMonth = `t.book_id = $1::uuid AND t.day >= $2::text::date AND t.day < ($2::text::date + interval '1 month')`

const filterTransactions = filterTransactionMonth + `
	AND (NULLIF($3, '')::uuid IS NULL OR NULLIF($3, '')::uuid IN (t.account_id, t.from_account_id, t.to_account_id))
	AND (NULLIF($4, '')::uuid IS NULL OR ` + transactionCategory + ` = NULLIF($4, '')::uuid)
	AND ($5 = '' OR t.kind = $5)
	AND (t.currency = $6 OR ($6 = 'CNY' AND t.debit_amount_minor > 0))`

type transactionSums struct {
	income, expense, refund int64
}

const cashflowBusinessJoin = `
	LEFT JOIN ledger_tx_business_links l ON l.book_id = t.book_id AND l.transaction_id = t.id
	LEFT JOIN ledger_loan_repayments lr ON lr.book_id = t.book_id AND l.business_type = 'loan_repayment' AND lr.id = l.business_id`

// cashflowSumColumns 返回统一收支口径的 (income, expense, refund) 聚合列，
// 依赖调用方在 FROM 子句中包含 cashflowBusinessJoin（表别名为 t、l、lr）。
// includeLoanInterestExpr 为 SQL 布尔表达式（如 "TRUE" 或 "$4::boolean"）。
func cashflowSumColumns(includeLoanInterestExpr string) string {
	return `
	COALESCE(sum(t.amount_minor) FILTER (WHERE t.kind = 'income' AND l.transaction_id IS NULL), 0)::bigint,
	COALESCE(sum(CASE WHEN l.business_type = 'loan_repayment' THEN COALESCE(lr.interest_minor, 0) ELSE t.amount_minor END)
		FILTER (WHERE t.kind = 'expense' AND (l.transaction_id IS NULL OR (` + includeLoanInterestExpr + ` AND l.business_type = 'loan_repayment'))), 0)::bigint,
	COALESCE(sum(t.amount_minor) FILTER (WHERE t.kind = 'refund' AND l.transaction_id IS NULL), 0)::bigint`
}

func sumTransactions(ctx context.Context, tx pgx.Tx, bookID string, f TransactionFilter) (transactionSums, error) {
	var s transactionSums
	err := tx.QueryRow(ctx, `SELECT `+cashflowSumColumns("TRUE")+`
		FROM ledger_transactions t `+cashflowBusinessJoin+` WHERE `+filterTransactions,
		bookID, f.Month+"-01", f.AccountID, f.CategoryID, f.Kind, f.Currency).Scan(&s.income, &s.expense, &s.refund)
	return s, err
}

func reportMonthSums(ctx context.Context, tx pgx.Tx, bookID, firstMonth, lastMonth, currency string) (map[string]transactionSums, error) {
	rows, err := tx.Query(ctx, `SELECT to_char(t.day, 'YYYY-MM'), `+cashflowSumColumns("TRUE")+`
		FROM ledger_transactions t `+cashflowBusinessJoin+`
		WHERE t.book_id = $1::uuid AND t.day >= $2::text::date AND t.day < ($3::text::date + interval '1 month')
			AND t.currency = $4 AND t.kind <> 'transfer'
		GROUP BY 1`, bookID, firstMonth+"-01", lastMonth+"-01", currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	months := make(map[string]transactionSums)
	for rows.Next() {
		var month string
		var s transactionSums
		if err := rows.Scan(&month, &s.income, &s.expense, &s.refund); err != nil {
			return nil, err
		}
		months[month] = s
	}
	return months, rows.Err()
}

type expenseCategorySums struct {
	id, name string
	sums     transactionSums
}

func reportCategorySums(ctx context.Context, tx pgx.Tx, bookID, month, currency string) ([]expenseCategorySums, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text, c.name, `+cashflowSumColumns("TRUE")+`
		FROM ledger_transactions t `+cashflowBusinessJoin+`
		JOIN ledger_categories c ON c.book_id = t.book_id AND c.id = `+transactionCategory+`
		WHERE `+filterTransactionMonth+` AND t.kind IN ('expense', 'refund') AND t.currency = $3
		GROUP BY c.id, c.name`, bookID, month+"-01", currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var categories []expenseCategorySums
	for rows.Next() {
		var c expenseCategorySums
		if err := rows.Scan(&c.id, &c.name, &c.sums.income, &c.sums.expense, &c.sums.refund); err != nil {
			return nil, err
		}
		categories = append(categories, c)
	}
	return categories, rows.Err()
}

func transactionPage(ctx context.Context, tx pgx.Tx, bookID string, f TransactionFilter, after *pageCursor) ([]Transaction, error) {
	query := `SELECT ` + transactionColumns + ` FROM ledger_transactions t WHERE ` + filterTransactions
	args := []any{bookID, f.Month + "-01", f.AccountID, f.CategoryID, f.Kind, f.Currency, f.Limit + 1}
	if after != nil {
		query += ` AND (t.day, t.created_at, t.id) < ($8::text::date, $9::timestamptz, $10::uuid)`
		args = append(args, after.Date, after.CreatedAt, after.ID)
	}
	rows, err := tx.Query(ctx, query+` ORDER BY t.day DESC, t.created_at DESC, t.id DESC LIMIT $7`, args...)
	if err != nil {
		return nil, err
	}
	return collectTransactions(rows)
}

func refundsForExpense(ctx context.Context, tx pgx.Tx, bookID, id string) ([]Transaction, error) {
	rows, err := tx.Query(ctx, `SELECT `+transactionColumns+`
		FROM ledger_transactions t WHERE t.book_id = $1::uuid AND t.original_expense_id = $2::uuid
		ORDER BY t.day DESC, t.created_at DESC, t.id DESC`, bookID, id)
	if err != nil {
		return nil, err
	}
	return collectTransactions(rows)
}

func collectTransactions(rows pgx.Rows) ([]Transaction, error) {
	defer rows.Close()
	transactions := make([]Transaction, 0)
	for rows.Next() {
		t, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		transactions = append(transactions, t)
	}
	return transactions, rows.Err()
}

func findOperation(ctx context.Context, tx pgx.Tx, bookID, operationID string) (hash, response []byte, err error) {
	err = tx.QueryRow(ctx, `SELECT request_hash, response FROM ledger_transaction_operations
		WHERE book_id = $1::uuid AND operation_id = $2::uuid`, bookID, operationID).Scan(&hash, &response)
	return hash, response, rowError(err)
}

func recordOperation(ctx context.Context, tx pgx.Tx, bookID, operationID string, hash, response []byte) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_transaction_operations (book_id, operation_id, request_hash, response)
		VALUES ($1::uuid, $2::uuid, $3, $4::jsonb)`, bookID, operationID, hash, response)
	return err
}
