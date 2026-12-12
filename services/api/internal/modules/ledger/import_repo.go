package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func findImportReference(ctx context.Context, tx pgx.Tx, bookID, key string) (Transaction, string, error) {
	var id, digest string
	err := tx.QueryRow(ctx, `SELECT id::text, import_references ->> $2::text
		FROM ledger_transactions WHERE book_id = $1::uuid AND import_references ? $2::text`, bookID, key).Scan(&id, &digest)
	if err != nil {
		return Transaction{}, "", rowError(err)
	}
	t, err := findTransaction(ctx, tx, bookID, id)
	return t, digest, err
}

// The caller holds the book lock and has checked the key against the entire book.
func addImportReference(ctx context.Context, tx pgx.Tx, bookID, id, key, digest string) error {
	_, err := tx.Exec(ctx, `UPDATE ledger_transactions
		SET import_references = import_references || jsonb_build_object($3::text, $4::text)
		WHERE book_id = $1::uuid AND id = $2::uuid`, bookID, id, key, digest)
	return err
}

func importCandidates(ctx context.Context, tx pgx.Tx, bookID string, row ImportRow) ([]Transaction, error) {
	in := row.Input
	rows, err := tx.Query(ctx, `SELECT `+transactionColumns+`
		FROM ledger_transactions t
		WHERE t.book_id = $1::uuid AND t.kind = $2 AND t.currency = $3
		  AND t.day BETWEEN $4::text::date - 3 AND $4::text::date + 3 AND t.amount_minor = $5
		  AND t.account_id IS NOT DISTINCT FROM NULLIF($6, '')::uuid
		  AND t.from_account_id IS NOT DISTINCT FROM NULLIF($7, '')::uuid
		  AND t.to_account_id IS NOT DISTINCT FROM NULLIF($8, '')::uuid
		  AND t.original_expense_id IS NOT DISTINCT FROM NULLIF($9, '')::uuid
		ORDER BY abs(t.day - $4::text::date), t.created_at DESC, t.id DESC LIMIT 12`,
		bookID, in.Kind, row.Currency, in.Date, in.AmountMinor, in.AccountID, in.FromAccountID, in.ToAccountID, in.OriginalExpenseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectTransactions(rows)
}

func importRefundOriginals(ctx context.Context, tx pgx.Tx, bookID string, row ImportRow) ([]Transaction, error) {
	rows, err := tx.Query(ctx, `SELECT `+transactionColumns+`
		FROM ledger_transactions t
		WHERE t.book_id = $1::uuid AND t.kind = 'expense'
		  AND t.day <= $2::text::date AND t.currency = $3 AND t.amount_minor >= $4
		ORDER BY (t.account_id = NULLIF($5, '')::uuid) DESC NULLS LAST, t.day DESC, t.created_at DESC, t.id DESC LIMIT 30`,
		bookID, row.Input.Date, row.Currency, row.Input.AmountMinor, row.Input.AccountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectTransactions(rows)
}
