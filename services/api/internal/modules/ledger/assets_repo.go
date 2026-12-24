package ledger

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// --- Historical Account Snapshots ---

func accountSnapshotsOn(ctx context.Context, tx pgx.Tx, bookID, asOfDate string) ([]AccountSnapshot, error) {
	rows, err := tx.Query(ctx, `SELECT
		a.id::text, a.name, a.preset, a.currency, a.institution,
		to_char(a.opening_date, 'YYYY-MM-DD'), a.opening_balance_minor, a.archived,
		(a.opening_balance_minor + COALESCE((`+accountDelta+` AND t.day <= $2::text::date), 0))::bigint
		FROM ledger_accounts a
		WHERE a.book_id = $1::uuid AND a.opening_date <= $2::text::date
		ORDER BY a.created_at, a.id`, bookID, asOfDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AccountSnapshot, 0)
	for rows.Next() {
		var a Account
		var bal int64
		if err := rows.Scan(&a.ID, &a.Name, &a.Preset, &a.Currency, &a.Institution,
			&a.OpeningDate, &a.OpeningAmountMinor, &a.Archived, &bal); err != nil {
			return nil, err
		}
		a.Kind = accountKind(a.Preset)
		if a.Kind == "credit" {
			a.OpeningAmountMinor = -a.OpeningAmountMinor
		}
		a.BalanceMinor = bal
		out = append(out, AccountSnapshot{Account: a, BalanceMinor: bal})
	}
	return out, rows.Err()
}

func earliestAccountOpeningDate(ctx context.Context, tx pgx.Tx, bookID string) (string, bool, error) {
	var date *string
	err := tx.QueryRow(ctx, `SELECT to_char(min(opening_date), 'YYYY-MM-DD') FROM ledger_accounts WHERE book_id = $1::uuid`, bookID).Scan(&date)
	if err != nil {
		return "", false, err
	}
	if date == nil {
		return "", false, nil
	}
	return *date, true, nil
}

// --- FX Rates ---

func listFXRates(ctx context.Context, tx pgx.Tx, bookID string) ([]FXRate, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, currency, to_char(rate_date, 'YYYY-MM-DD'),
		auto_rate, auto_source, manual_rate, updated_at
		FROM ledger_fx_rates WHERE book_id = $1::uuid
		ORDER BY rate_date DESC, currency ASC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]FXRate, 0)
	for rows.Next() {
		var r FXRate
		if err := rows.Scan(&r.ID, &r.Currency, &r.RateDate, &r.AutoRate, &r.AutoSource, &r.ManualRate, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Effective, r.Source = effectiveFXRate(r)
		out = append(out, r)
	}
	return out, rows.Err()
}

func upsertAutoFXRate(ctx context.Context, tx pgx.Tx, bookID, id, currency, rateDate, autoRate, source string) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_fx_rates (id, book_id, currency, rate_date, auto_rate, auto_source, updated_at)
		VALUES ($1::uuid, $2::uuid, $3, $4::text::date, $5, $6, now())
		ON CONFLICT (book_id, currency, rate_date) DO UPDATE
		SET auto_rate = EXCLUDED.auto_rate, auto_source = EXCLUDED.auto_source, updated_at = now()`,
		id, bookID, currency, rateDate, autoRate, source)
	return err
}

func upsertManualFXRate(ctx context.Context, tx pgx.Tx, bookID, id, currency, rateDate, manualRate string) error {
	if manualRate == "" {
		_, err := tx.Exec(ctx, `UPDATE ledger_fx_rates SET manual_rate = '', updated_at = now()
			WHERE book_id = $1::uuid AND currency = $2 AND rate_date = $3::text::date`, bookID, currency, rateDate)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM ledger_fx_rates
			WHERE book_id = $1::uuid AND currency = $2 AND rate_date = $3::text::date
			AND auto_rate = '' AND manual_rate = ''`, bookID, currency, rateDate)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO ledger_fx_rates (id, book_id, currency, rate_date, manual_rate, updated_at)
		VALUES ($1::uuid, $2::uuid, $3, $4::text::date, $5, now())
		ON CONFLICT (book_id, currency, rate_date) DO UPDATE
		SET manual_rate = EXCLUDED.manual_rate, updated_at = now()`,
		id, bookID, currency, rateDate, manualRate)
	return err
}

// --- Business Links ---

type txBusinessLink struct {
	ID            string
	TransactionID string
	BusinessType  string
	BusinessID    string
	OriginalKind  string
	OriginalCatID *string
	LinkedAmount  int64
}

func findTxBusinessLink(ctx context.Context, tx pgx.Tx, bookID, txID string) (txBusinessLink, error) {
	var l txBusinessLink
	err := tx.QueryRow(ctx, `SELECT id::text, transaction_id::text, business_type, business_id::text,
		original_kind, original_cat_id::text, linked_amount
		FROM ledger_tx_business_links WHERE book_id = $1::uuid AND transaction_id = $2::uuid`, bookID, txID).
		Scan(&l.ID, &l.TransactionID, &l.BusinessType, &l.BusinessID, &l.OriginalKind, &l.OriginalCatID, &l.LinkedAmount)
	return l, rowError(err)
}

func listTxBusinessLinks(ctx context.Context, tx pgx.Tx, bookID string) ([]txBusinessLink, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, transaction_id::text, business_type, business_id::text,
		original_kind, original_cat_id::text, linked_amount
		FROM ledger_tx_business_links WHERE book_id = $1::uuid`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]txBusinessLink, 0)
	for rows.Next() {
		var l txBusinessLink
		if err := rows.Scan(&l.ID, &l.TransactionID, &l.BusinessType, &l.BusinessID, &l.OriginalKind, &l.OriginalCatID, &l.LinkedAmount); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func insertTxBusinessLink(ctx context.Context, tx pgx.Tx, bookID string, l txBusinessLink) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_tx_business_links
		(id, book_id, transaction_id, business_type, business_id, original_kind, original_cat_id, linked_amount)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5::uuid, $6, $7::uuid, $8)`,
		l.ID, bookID, l.TransactionID, l.BusinessType, l.BusinessID, l.OriginalKind, l.OriginalCatID, l.LinkedAmount)
	return err
}

func deleteTxBusinessLinkByBusiness(ctx context.Context, tx pgx.Tx, bookID, businessType, businessID string) error {
	_, err := tx.Exec(ctx, `DELETE FROM ledger_tx_business_links
		WHERE book_id = $1::uuid AND business_type = $2 AND business_id = $3::uuid`,
		bookID, businessType, businessID)
	return err
}

func hasRefundsForTransaction(ctx context.Context, tx pgx.Tx, bookID, txID string) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger_transactions
		WHERE book_id = $1::uuid AND original_expense_id = $2::uuid)`, bookID, txID).Scan(&exists)
	return exists, err
}

// --- Loans ---

func listLoans(ctx context.Context, tx pgx.Tx, bookID string) ([]Loan, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, name, institution, currency, mode, repayment_method,
		to_char(start_date, 'YYYY-MM-DD'), initial_principal_minor, annual_rate, total_periods,
		to_char(next_due_date, 'YYYY-MM-DD'), category_id::text, archived
		FROM ledger_loans WHERE book_id = $1::uuid ORDER BY created_at, id`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Loan, 0)
	for rows.Next() {
		var l Loan
		if err := rows.Scan(&l.ID, &l.Name, &l.Institution, &l.Currency, &l.Mode, &l.RepaymentMethod,
			&l.StartDate, &l.InitialPrincipalMinor, &l.AnnualRate, &l.TotalPeriods,
			&l.NextDueDate, &l.CategoryID, &l.Archived); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func findLoan(ctx context.Context, tx pgx.Tx, bookID, id string) (Loan, error) {
	var l Loan
	err := tx.QueryRow(ctx, `SELECT id::text, name, institution, currency, mode, repayment_method,
		to_char(start_date, 'YYYY-MM-DD'), initial_principal_minor, annual_rate, total_periods,
		to_char(next_due_date, 'YYYY-MM-DD'), category_id::text, archived
		FROM ledger_loans WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, id).
		Scan(&l.ID, &l.Name, &l.Institution, &l.Currency, &l.Mode, &l.RepaymentMethod,
			&l.StartDate, &l.InitialPrincipalMinor, &l.AnnualRate, &l.TotalPeriods,
			&l.NextDueDate, &l.CategoryID, &l.Archived)
	return l, rowError(err)
}

func insertLoan(ctx context.Context, tx pgx.Tx, bookID string, l Loan) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_loans
		(id, book_id, name, institution, currency, mode, repayment_method, start_date,
		 initial_principal_minor, annual_rate, total_periods, next_due_date, category_id, archived)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8::text::date, $9, $10, $11, $12::text::date, $13::uuid, $14)`,
		l.ID, bookID, l.Name, l.Institution, l.Currency, l.Mode, l.RepaymentMethod, l.StartDate,
		l.InitialPrincipalMinor, l.AnnualRate, l.TotalPeriods, l.NextDueDate, l.CategoryID, l.Archived)
	return err
}

func listLoanRepayments(ctx context.Context, tx pgx.Tx, bookID, loanID string) ([]LoanRepayment, error) {
	q := `SELECT r.id::text, r.loan_id::text, to_char(r.day, 'YYYY-MM-DD'), r.period_no, r.is_prepayment,
		r.principal_minor, r.interest_minor, r.total_minor, r.account_id::text, r.category_id::text,
		r.transaction_id::text, r.note,
		(r.needs_review OR (t.id IS NOT NULL AND t.amount_minor <> r.total_minor))
		FROM ledger_loan_repayments r
		LEFT JOIN ledger_transactions t ON t.book_id = r.book_id AND t.id = r.transaction_id
		WHERE r.book_id = $1::uuid`
	args := []any{bookID}
	if loanID != "" {
		q += ` AND r.loan_id = $2::uuid`
		args = append(args, loanID)
	}
	q += ` ORDER BY r.day ASC, r.created_at ASC, r.id ASC`
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LoanRepayment, 0)
	for rows.Next() {
		var r LoanRepayment
		if err := rows.Scan(&r.ID, &r.LoanID, &r.Date, &r.PeriodNo, &r.IsPrepayment,
			&r.PrincipalMinor, &r.InterestMinor, &r.TotalMinor, &r.AccountID, &r.CategoryID,
			&r.TransactionID, &r.Note, &r.NeedsReview); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func insertLoanRepayment(ctx context.Context, tx pgx.Tx, bookID string, r LoanRepayment) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_loan_repayments
		(id, book_id, loan_id, day, period_no, is_prepayment, principal_minor, interest_minor, total_minor,
		 account_id, category_id, transaction_id, note, needs_review)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::text::date, $5, $6, $7, $8, $9, $10::uuid, $11::uuid, $12::uuid, $13, $14)`,
		r.ID, bookID, r.LoanID, r.Date, r.PeriodNo, r.IsPrepayment, r.PrincipalMinor, r.InterestMinor, r.TotalMinor,
		r.AccountID, r.CategoryID, r.TransactionID, r.Note, r.NeedsReview)
	return err
}

func deleteLoanRepayment(ctx context.Context, tx pgx.Tx, bookID, loanID, repaymentID string) error {
	tag, err := tx.Exec(ctx, `DELETE FROM ledger_loan_repayments
		WHERE book_id = $1::uuid AND loan_id = $2::uuid AND id = $3::uuid`, bookID, loanID, repaymentID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func listAllLoanAdjustments(ctx context.Context, tx pgx.Tx, bookID string) ([]LoanAdjustment, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, loan_id::text, to_char(effective_date, 'YYYY-MM-DD'),
		kind, strategy, new_annual_rate, new_remaining_periods, prepayment_minor, note
		FROM ledger_loan_adjustments WHERE book_id = $1::uuid
		ORDER BY effective_date ASC, created_at ASC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LoanAdjustment, 0)
	for rows.Next() {
		var a LoanAdjustment
		if err := rows.Scan(&a.ID, &a.LoanID, &a.EffectiveDate, &a.Kind, &a.Strategy,
			&a.NewAnnualRate, &a.NewRemainingPeriods, &a.PrepaymentMinor, &a.Note); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func listLinkableTransactions(ctx context.Context, tx pgx.Tx, bookID, kind, accountID, currency string) ([]LinkableTransaction, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, t.kind, to_char(t.day, 'YYYY-MM-DD'),
			t.account_id::text, a.name, COALESCE(t.category_id::text, ''), COALESCE(c.name, ''),
			t.currency, t.amount_minor, t.note, t.version
		FROM ledger_transactions t
		JOIN ledger_accounts a ON a.book_id = t.book_id AND a.id = t.account_id
		LEFT JOIN ledger_categories c ON c.book_id = t.book_id AND c.id = t.category_id
		LEFT JOIN ledger_tx_business_links l ON l.book_id = t.book_id AND l.transaction_id = t.id
		WHERE t.book_id = $1::uuid
		  AND t.kind IN ('expense', 'income')
		  AND ($2 = '' OR t.kind = $2)
		  AND (NULLIF($3, '')::uuid IS NULL OR t.account_id = NULLIF($3, '')::uuid)
		  AND ($4 = '' OR t.currency = $4)
		  AND l.transaction_id IS NULL
		  AND NOT EXISTS (
			  SELECT 1 FROM ledger_transactions ref
			  WHERE ref.book_id = t.book_id AND ref.original_expense_id = t.id
		  )
		ORDER BY t.day DESC, t.created_at DESC
		LIMIT 100`, bookID, kind, accountID, currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LinkableTransaction, 0)
	for rows.Next() {
		var item LinkableTransaction
		if err := rows.Scan(&item.ID, &item.Kind, &item.Date, &item.AccountID, &item.AccountName,
			&item.CategoryID, &item.CategoryName, &item.Currency, &item.AmountMinor, &item.Note, &item.Version); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func listAllBookIDs(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT id::text FROM ledger_books`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func listLoanAdjustments(ctx context.Context, tx pgx.Tx, bookID, loanID string) ([]LoanAdjustment, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, loan_id::text, to_char(effective_date, 'YYYY-MM-DD'),
		kind, strategy, new_annual_rate, new_remaining_periods, prepayment_minor, note
		FROM ledger_loan_adjustments WHERE book_id = $1::uuid AND loan_id = $2::uuid
		ORDER BY effective_date ASC, created_at ASC`, bookID, loanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LoanAdjustment, 0)
	for rows.Next() {
		var a LoanAdjustment
		if err := rows.Scan(&a.ID, &a.LoanID, &a.EffectiveDate, &a.Kind, &a.Strategy,
			&a.NewAnnualRate, &a.NewRemainingPeriods, &a.PrepaymentMinor, &a.Note); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func insertLoanAdjustment(ctx context.Context, tx pgx.Tx, bookID string, a LoanAdjustment) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_loan_adjustments
		(id, book_id, loan_id, effective_date, kind, strategy, new_annual_rate, new_remaining_periods, prepayment_minor, note)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::text::date, $5, $6, $7, $8, $9, $10)`,
		a.ID, bookID, a.LoanID, a.EffectiveDate, a.Kind, a.Strategy, a.NewAnnualRate, a.NewRemainingPeriods, a.PrepaymentMinor, a.Note)
	return err
}

// --- Receivables ---

func listReceivables(ctx context.Context, tx pgx.Tx, bookID string) ([]Receivable, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, counterparty, kind, currency, principal_minor,
		to_char(start_date, 'YYYY-MM-DD'), to_char(due_date, 'YYYY-MM-DD'), is_opening,
		account_id::text, budget_category_id::text, transaction_id::text, note
		FROM ledger_receivables WHERE book_id = $1::uuid ORDER BY start_date DESC, created_at DESC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Receivable, 0)
	for rows.Next() {
		var r Receivable
		if err := rows.Scan(&r.ID, &r.Counterparty, &r.Kind, &r.Currency, &r.PrincipalMinor,
			&r.StartDate, &r.DueDate, &r.IsOpening, &r.AccountID, &r.BudgetCategoryID, &r.TransactionID, &r.Note); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func findReceivable(ctx context.Context, tx pgx.Tx, bookID, id string) (Receivable, error) {
	var r Receivable
	err := tx.QueryRow(ctx, `SELECT id::text, counterparty, kind, currency, principal_minor,
		to_char(start_date, 'YYYY-MM-DD'), to_char(due_date, 'YYYY-MM-DD'), is_opening,
		account_id::text, budget_category_id::text, transaction_id::text, note
		FROM ledger_receivables WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, id).
		Scan(&r.ID, &r.Counterparty, &r.Kind, &r.Currency, &r.PrincipalMinor,
			&r.StartDate, &r.DueDate, &r.IsOpening, &r.AccountID, &r.BudgetCategoryID, &r.TransactionID, &r.Note)
	return r, rowError(err)
}

func insertReceivable(ctx context.Context, tx pgx.Tx, bookID string, r Receivable) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_receivables
		(id, book_id, counterparty, kind, currency, principal_minor, start_date, due_date,
		 is_opening, account_id, budget_category_id, transaction_id, note)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7::text::date, $8::text::date, $9, $10::uuid, $11::uuid, $12::uuid, $13)`,
		r.ID, bookID, r.Counterparty, r.Kind, r.Currency, r.PrincipalMinor, r.StartDate, r.DueDate,
		r.IsOpening, r.AccountID, r.BudgetCategoryID, r.TransactionID, r.Note)
	return err
}

func listReceivableEvents(ctx context.Context, tx pgx.Tx, bookID, receivableID string) ([]ReceivableEvent, error) {
	q := `SELECT id::text, receivable_id::text, kind, to_char(day, 'YYYY-MM-DD'), amount_minor,
		account_id::text, loss_category_id::text, transaction_id::text, note
		FROM ledger_receivable_events WHERE book_id = $1::uuid`
	args := []any{bookID}
	if receivableID != "" {
		q += ` AND receivable_id = $2::uuid`
		args = append(args, receivableID)
	}
	q += ` ORDER BY day ASC, created_at ASC`
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReceivableEvent, 0)
	for rows.Next() {
		var e ReceivableEvent
		if err := rows.Scan(&e.ID, &e.ReceivableID, &e.Kind, &e.Date, &e.AmountMinor,
			&e.AccountID, &e.LossCategoryID, &e.TransactionID, &e.Note); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func insertReceivableEvent(ctx context.Context, tx pgx.Tx, bookID string, e ReceivableEvent) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_receivable_events
		(id, book_id, receivable_id, kind, day, amount_minor, account_id, loss_category_id, transaction_id, note)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5::text::date, $6, $7::uuid, $8::uuid, $9::uuid, $10)`,
		e.ID, bookID, e.ReceivableID, e.Kind, e.Date, e.AmountMinor, e.AccountID, e.LossCategoryID, e.TransactionID, e.Note)
	return err
}

// --- Investments ---

func listInvestmentAccounts(ctx context.Context, tx pgx.Tx, bookID string) ([]InvestmentAccount, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, name, institution, mode, currency,
		to_char(opening_date, 'YYYY-MM-DD'), opening_cash_minor, liquid_within_30d, archived
		FROM ledger_investment_accounts WHERE book_id = $1::uuid ORDER BY created_at, id`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InvestmentAccount, 0)
	for rows.Next() {
		var a InvestmentAccount
		if err := rows.Scan(&a.ID, &a.Name, &a.Institution, &a.Mode, &a.Currency,
			&a.OpeningDate, &a.OpeningCashMinor, &a.LiquidWithin30d, &a.Archived); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func findInvestmentAccount(ctx context.Context, tx pgx.Tx, bookID, id string) (InvestmentAccount, error) {
	var a InvestmentAccount
	err := tx.QueryRow(ctx, `SELECT id::text, name, institution, mode, currency,
		to_char(opening_date, 'YYYY-MM-DD'), opening_cash_minor, liquid_within_30d, archived
		FROM ledger_investment_accounts WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, id).
		Scan(&a.ID, &a.Name, &a.Institution, &a.Mode, &a.Currency,
			&a.OpeningDate, &a.OpeningCashMinor, &a.LiquidWithin30d, &a.Archived)
	return a, rowError(err)
}

func insertInvestmentAccount(ctx context.Context, tx pgx.Tx, bookID string, a InvestmentAccount) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_investment_accounts
		(id, book_id, name, institution, mode, currency, opening_date, opening_cash_minor, liquid_within_30d, archived)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7::text::date, $8, $9, $10)`,
		a.ID, bookID, a.Name, a.Institution, a.Mode, a.Currency, a.OpeningDate, a.OpeningCashMinor, a.LiquidWithin30d, a.Archived)
	return err
}

func listInvestmentValuations(ctx context.Context, tx pgx.Tx, bookID, accountID string) ([]InvestmentValuation, error) {
	q := `SELECT id::text, account_id::text, to_char(valuation_date, 'YYYY-MM-DD'), value_minor, included_transfer_ids, note
		FROM ledger_investment_valuations WHERE book_id = $1::uuid`
	args := []any{bookID}
	if accountID != "" {
		q += ` AND account_id = $2::uuid`
		args = append(args, accountID)
	}
	q += ` ORDER BY valuation_date DESC, created_at DESC`
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InvestmentValuation, 0)
	for rows.Next() {
		var v InvestmentValuation
		if err := rows.Scan(&v.ID, &v.AccountID, &v.ValuationDate, &v.ValueMinor, &v.IncludedTransferIDs, &v.Note); err != nil {
			return nil, err
		}
		if v.IncludedTransferIDs == nil {
			v.IncludedTransferIDs = []string{}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func insertInvestmentValuation(ctx context.Context, tx pgx.Tx, bookID string, v InvestmentValuation) error {
	ids := v.IncludedTransferIDs
	if ids == nil {
		ids = []string{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO ledger_investment_valuations
		(id, book_id, account_id, valuation_date, value_minor, included_transfer_ids, note)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::text::date, $5, $6, $7)`,
		v.ID, bookID, v.AccountID, v.ValuationDate, v.ValueMinor, ids, v.Note)
	return err
}

func listInvestmentTransfers(ctx context.Context, tx pgx.Tx, bookID, accountID string) ([]InvestmentTransfer, error) {
	q := `SELECT id::text, investment_account_id::text, direction, to_char(day, 'YYYY-MM-DD'),
		amount_minor, bank_account_id::text, transaction_id::text, note
		FROM ledger_investment_transfers WHERE book_id = $1::uuid`
	args := []any{bookID}
	if accountID != "" {
		q += ` AND investment_account_id = $2::uuid`
		args = append(args, accountID)
	}
	q += ` ORDER BY day ASC, created_at ASC`
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InvestmentTransfer, 0)
	for rows.Next() {
		var t InvestmentTransfer
		if err := rows.Scan(&t.ID, &t.InvestmentAccountID, &t.Direction, &t.Date, &t.AmountMinor,
			&t.BankAccountID, &t.TransactionID, &t.Note); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func insertInvestmentTransfer(ctx context.Context, tx pgx.Tx, bookID string, t InvestmentTransfer) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_investment_transfers
		(id, book_id, investment_account_id, direction, day, amount_minor, bank_account_id, transaction_id, note)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5::text::date, $6, $7::uuid, $8::uuid, $9)`,
		t.ID, bookID, t.InvestmentAccountID, t.Direction, t.Date, t.AmountMinor, t.BankAccountID, t.TransactionID, t.Note)
	return err
}

func listInvestmentHoldings(ctx context.Context, tx pgx.Tx, bookID, accountID string) ([]InvestmentHolding, error) {
	q := `SELECT id::text, account_id::text, asset_class, symbol, name, market, share_class, currency, unit, metadata
		FROM ledger_investment_holdings WHERE book_id = $1::uuid`
	args := []any{bookID}
	if accountID != "" {
		q += ` AND account_id = $2::uuid`
		args = append(args, accountID)
	}
	q += ` ORDER BY created_at ASC, id ASC`
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InvestmentHolding, 0)
	for rows.Next() {
		var h InvestmentHolding
		var rawMeta []byte
		if err := rows.Scan(&h.ID, &h.AccountID, &h.AssetClass, &h.Symbol, &h.Name, &h.Market, &h.ShareClass,
			&h.Currency, &h.Unit, &rawMeta); err != nil {
			return nil, err
		}
		if len(rawMeta) > 0 {
			_ = json.Unmarshal(rawMeta, &h.Metadata)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func findInvestmentHolding(ctx context.Context, tx pgx.Tx, bookID, holdingID string) (InvestmentHolding, error) {
	var h InvestmentHolding
	var rawMeta []byte
	err := tx.QueryRow(ctx, `SELECT id::text, account_id::text, asset_class, symbol, name, market, share_class, currency, unit, metadata
		FROM ledger_investment_holdings WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, holdingID).
		Scan(&h.ID, &h.AccountID, &h.AssetClass, &h.Symbol, &h.Name, &h.Market, &h.ShareClass,
			&h.Currency, &h.Unit, &rawMeta)
	if err != nil {
		return h, rowError(err)
	}
	if len(rawMeta) > 0 {
		_ = json.Unmarshal(rawMeta, &h.Metadata)
	}
	return h, nil
}

func insertInvestmentHolding(ctx context.Context, tx pgx.Tx, bookID string, h InvestmentHolding) error {
	metaBytes := []byte("{}")
	if len(h.Metadata) > 0 {
		if b, err := json.Marshal(h.Metadata); err == nil {
			metaBytes = b
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO ledger_investment_holdings
		(id, book_id, account_id, asset_class, symbol, name, market, share_class, currency, unit, metadata)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8, $9, $10, $11::jsonb)`,
		h.ID, bookID, h.AccountID, h.AssetClass, h.Symbol, h.Name, h.Market, h.ShareClass, h.Currency, h.Unit, metaBytes)
	return err
}

func listInvestmentTrades(ctx context.Context, tx pgx.Tx, bookID, holdingID string) ([]InvestmentTrade, error) {
	q := `SELECT id::text, holding_id::text, kind, to_char(day, 'YYYY-MM-DD'), quantity, price, amount_minor, fee_minor, note, created_at
		FROM ledger_investment_trades WHERE book_id = $1::uuid`
	args := []any{bookID}
	if holdingID != "" {
		q += ` AND holding_id = $2::uuid`
		args = append(args, holdingID)
	}
	q += ` ORDER BY day ASC, created_at ASC, id ASC`
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InvestmentTrade, 0)
	for rows.Next() {
		var t InvestmentTrade
		if err := rows.Scan(&t.ID, &t.HoldingID, &t.Kind, &t.Date, &t.Quantity, &t.Price, &t.AmountMinor, &t.FeeMinor, &t.Note, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func insertInvestmentTrade(ctx context.Context, tx pgx.Tx, bookID string, t InvestmentTrade) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_investment_trades
		(id, book_id, holding_id, kind, day, quantity, price, amount_minor, fee_minor, note)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5::text::date, $6, $7, $8, $9, $10)`,
		t.ID, bookID, t.HoldingID, t.Kind, t.Date, t.Quantity, t.Price, t.AmountMinor, t.FeeMinor, t.Note)
	return err
}

type investmentQuoteRow struct {
	ID          string
	HoldingID   string
	QuoteDate   string
	AutoPrice   string
	AutoSource  string
	ManualPrice string
}

func listInvestmentQuotes(ctx context.Context, tx pgx.Tx, bookID string) ([]investmentQuoteRow, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, holding_id::text, to_char(quote_date, 'YYYY-MM-DD'),
		auto_price, auto_source, manual_price
		FROM ledger_investment_quotes WHERE book_id = $1::uuid ORDER BY quote_date DESC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]investmentQuoteRow, 0)
	for rows.Next() {
		var q investmentQuoteRow
		if err := rows.Scan(&q.ID, &q.HoldingID, &q.QuoteDate, &q.AutoPrice, &q.AutoSource, &q.ManualPrice); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func upsertManualInvestmentQuote(ctx context.Context, tx pgx.Tx, bookID, id, holdingID, quoteDate, manualPrice string) error {
	if manualPrice == "" {
		_, err := tx.Exec(ctx, `UPDATE ledger_investment_quotes SET manual_price = '', updated_at = now()
			WHERE book_id = $1::uuid AND holding_id = $2::uuid AND quote_date = $3::text::date`, bookID, holdingID, quoteDate)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM ledger_investment_quotes
			WHERE book_id = $1::uuid AND holding_id = $2::uuid AND quote_date = $3::text::date
			AND auto_price = '' AND manual_price = ''`, bookID, holdingID, quoteDate)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO ledger_investment_quotes
		(id, book_id, holding_id, quote_date, manual_price, updated_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::text::date, $5, now())
		ON CONFLICT (book_id, holding_id, quote_date) DO UPDATE
		SET manual_price = EXCLUDED.manual_price, updated_at = now()`,
		id, bookID, holdingID, quoteDate, manualPrice)
	return err
}

// --- Physical Assets ---

func listPhysicalAssets(ctx context.Context, tx pgx.Tx, bookID string) ([]PhysicalAsset, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, name, category, currency, acquisition_mode,
		to_char(acquired_date, 'YYYY-MM-DD'), ownership_ratio_bps, valuation_mode,
		initial_value_minor, residual_value_minor, depreciation_months, linked_loan_id::text,
		disposal_kind, to_char(disposal_date, 'YYYY-MM-DD'), disposal_proceeds_minor, disposal_fee_minor, note
		FROM ledger_physical_assets WHERE book_id = $1::uuid ORDER BY acquired_date DESC, created_at DESC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PhysicalAsset, 0)
	for rows.Next() {
		var p PhysicalAsset
		if err := rows.Scan(&p.ID, &p.Name, &p.Category, &p.Currency, &p.AcquisitionMode,
			&p.AcquiredDate, &p.OwnershipRatioBps, &p.ValuationMode,
			&p.InitialValueMinor, &p.ResidualValueMinor, &p.DepreciationMonths, &p.LinkedLoanID,
			&p.DisposalKind, &p.DisposalDate, &p.DisposalProceedsMinor, &p.DisposalFeeMinor, &p.Note); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func findPhysicalAsset(ctx context.Context, tx pgx.Tx, bookID, id string) (PhysicalAsset, error) {
	var p PhysicalAsset
	err := tx.QueryRow(ctx, `SELECT id::text, name, category, currency, acquisition_mode,
		to_char(acquired_date, 'YYYY-MM-DD'), ownership_ratio_bps, valuation_mode,
		initial_value_minor, residual_value_minor, depreciation_months, linked_loan_id::text,
		disposal_kind, to_char(disposal_date, 'YYYY-MM-DD'), disposal_proceeds_minor, disposal_fee_minor, note
		FROM ledger_physical_assets WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, id).
		Scan(&p.ID, &p.Name, &p.Category, &p.Currency, &p.AcquisitionMode,
			&p.AcquiredDate, &p.OwnershipRatioBps, &p.ValuationMode,
			&p.InitialValueMinor, &p.ResidualValueMinor, &p.DepreciationMonths, &p.LinkedLoanID,
			&p.DisposalKind, &p.DisposalDate, &p.DisposalProceedsMinor, &p.DisposalFeeMinor, &p.Note)
	return p, rowError(err)
}

func insertPhysicalAsset(ctx context.Context, tx pgx.Tx, bookID string, p PhysicalAsset, purchaseAccID, purchaseTxID *string) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_physical_assets
		(id, book_id, name, category, currency, acquisition_mode, acquired_date, ownership_ratio_bps,
		 valuation_mode, initial_value_minor, residual_value_minor, depreciation_months, linked_loan_id,
		 purchase_account_id, purchase_tx_id, note)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7::text::date, $8, $9, $10, $11, $12, $13::uuid, $14::uuid, $15::uuid, $16)`,
		p.ID, bookID, p.Name, p.Category, p.Currency, p.AcquisitionMode, p.AcquiredDate, p.OwnershipRatioBps,
		p.ValuationMode, p.InitialValueMinor, p.ResidualValueMinor, p.DepreciationMonths, p.LinkedLoanID,
		purchaseAccID, purchaseTxID, p.Note)
	return err
}

func updatePhysicalDisposal(ctx context.Context, tx pgx.Tx, bookID, id, kind string, date *string, proceeds, fee int64, accID, txID *string) error {
	_, err := tx.Exec(ctx, `UPDATE ledger_physical_assets
		SET disposal_kind = $3, disposal_date = $4::text::date, disposal_proceeds_minor = $5,
		    disposal_fee_minor = $6, disposal_account_id = $7::uuid, disposal_tx_id = $8::uuid
		WHERE book_id = $1::uuid AND id = $2::uuid`,
		bookID, id, kind, date, proceeds, fee, accID, txID)
	return err
}

func listPhysicalValuations(ctx context.Context, tx pgx.Tx, bookID, assetID string) ([]PhysicalValuation, error) {
	q := `SELECT id::text, asset_id::text, to_char(valuation_date, 'YYYY-MM-DD'), value_minor,
		residual_value_minor, remaining_months, source, note
		FROM ledger_physical_valuations WHERE book_id = $1::uuid`
	args := []any{bookID}
	if assetID != "" {
		q += ` AND asset_id = $2::uuid`
		args = append(args, assetID)
	}
	q += ` ORDER BY valuation_date ASC, created_at ASC`
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PhysicalValuation, 0)
	for rows.Next() {
		var v PhysicalValuation
		if err := rows.Scan(&v.ID, &v.AssetID, &v.ValuationDate, &v.ValueMinor,
			&v.ResidualValueMinor, &v.RemainingMonths, &v.Source, &v.Note); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func insertPhysicalValuation(ctx context.Context, tx pgx.Tx, bookID string, v PhysicalValuation) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_physical_valuations
		(id, book_id, asset_id, valuation_date, value_minor, residual_value_minor, remaining_months, source, note)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::text::date, $5, $6, $7, $8, $9)`,
		v.ID, bookID, v.AssetID, v.ValuationDate, v.ValueMinor, v.ResidualValueMinor, v.RemainingMonths, v.Source, v.Note)
	return err
}

// --- Income/Expense Aggregation for Net Worth Change & Financial Health ---

func periodCashflowSummary(ctx context.Context, tx pgx.Tx, bookID, startDate, endDate string) (incomeMinor, expenseMinor int64, err error) {
	// Sum CNY income and net expense (expense minus refund) in (startDate, endDate]
	// excluding transactions linked to non-expense business transfers (receivable/investment/physical purchase/disposal)
	// and replacing linked loan repayments with only their interest_minor!
	err = tx.QueryRow(ctx, `
		WITH linked_tx AS (
			SELECT transaction_id, business_type, business_id
			FROM ledger_tx_business_links WHERE book_id = $1::uuid
		)
		SELECT
			COALESCE(SUM(CASE
				WHEN t.kind = 'income' AND l.transaction_id IS NULL THEN t.amount_minor
				ELSE 0
			END), 0)::bigint,
			COALESCE(SUM(CASE
				WHEN t.kind = 'expense' AND l.transaction_id IS NULL THEN t.amount_minor
				WHEN t.kind = 'refund' AND l.transaction_id IS NULL THEN -t.amount_minor
				WHEN l.business_type = 'loan_repayment' THEN COALESCE((
					SELECT r.interest_minor FROM ledger_loan_repayments r
					WHERE r.book_id = $1::uuid AND r.id = l.business_id
				), 0)
				ELSE 0
			END), 0)::bigint
		FROM ledger_transactions t
		LEFT JOIN linked_tx l ON l.transaction_id = t.id
		WHERE t.book_id = $1::uuid AND t.currency = 'CNY'
		  AND t.day > $2::text::date AND t.day <= $3::text::date`,
		bookID, startDate, endDate).Scan(&incomeMinor, &expenseMinor)
	return incomeMinor, expenseMinor, err
}
