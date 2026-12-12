package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func budgetOpenings(ctx context.Context, tx pgx.Tx, bookID, asOfDate string) ([]budgetOpening, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, preset, to_char(opening_date, 'YYYY-MM-DD'), opening_balance_minor
		FROM ledger_accounts WHERE book_id = $1::uuid AND opening_date <= $2::text::date AND currency = 'CNY'
		ORDER BY opening_date, created_at, id`, bookID, asOfDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var openings []budgetOpening
	for rows.Next() {
		var a budgetOpening
		var preset string
		if err := rows.Scan(&a.accountID, &preset, &a.date, &a.balance); err != nil {
			return nil, err
		}
		a.credit = accountKind(preset) == "credit"
		openings = append(openings, a)
	}
	return openings, rows.Err()
}

func budgetTransactions(ctx context.Context, tx pgx.Tx, bookID, asOfDate string) ([]Transaction, error) {
	rows, err := tx.Query(ctx, `SELECT `+transactionColumns+`
		FROM ledger_transactions t WHERE t.book_id = $1::uuid AND t.day <= $2::text::date
			AND (t.currency = 'CNY' OR t.debit_amount_minor > 0)
		ORDER BY t.day, t.created_at, t.id`, bookID, asOfDate)
	if err != nil {
		return nil, err
	}
	return collectTransactions(rows)
}

const movementColumns = `id::text, to_char(month, 'YYYY-MM'), kind, amount_minor,
	from_category_id::text, to_category_id::text, created_at, request_hash`

func scanMovement(row pgx.Row) (BudgetMovement, []byte, error) {
	var m BudgetMovement
	var hash []byte
	err := row.Scan(&m.ID, &m.Month, &m.Kind, &m.AmountMinor, &m.FromCategoryID, &m.ToCategoryID, &m.CreatedAt, &hash)
	m.CreatedAt = m.CreatedAt.UTC()
	return m, hash, rowError(err)
}

func budgetMovements(ctx context.Context, tx pgx.Tx, bookID, month string) ([]BudgetMovement, error) {
	rows, err := tx.Query(ctx, `SELECT `+movementColumns+` FROM ledger_budget_movements
		WHERE book_id = $1::uuid AND month <= ($2 || '-01')::date ORDER BY month, created_at, id`, bookID, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var movements []BudgetMovement
	for rows.Next() {
		m, _, err := scanMovement(rows)
		if err != nil {
			return nil, err
		}
		movements = append(movements, m)
	}
	return movements, rows.Err()
}

func findBudgetMovement(ctx context.Context, tx pgx.Tx, bookID, operationID string) (BudgetMovement, []byte, error) {
	return scanMovement(tx.QueryRow(ctx, `SELECT `+movementColumns+` FROM ledger_budget_movements
		WHERE book_id = $1::uuid AND operation_id = $2::uuid`, bookID, operationID))
}

func insertBudgetMovement(ctx context.Context, tx pgx.Tx, bookID, id, operationID string, hash []byte, in BudgetMovementInput) (BudgetMovement, error) {
	m, _, err := scanMovement(tx.QueryRow(ctx, `INSERT INTO ledger_budget_movements
		(id, book_id, operation_id, request_hash, month, kind, amount_minor, from_category_id, to_category_id)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, ($5 || '-01')::date, $6, $7, $8::uuid, $9::uuid)
		RETURNING `+movementColumns, id, bookID, operationID, hash, in.Month, in.Kind, in.AmountMinor, in.FromCategoryID, in.ToCategoryID))
	return m, err
}
