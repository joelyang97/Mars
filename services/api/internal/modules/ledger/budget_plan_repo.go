package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func budgetPlansForMonth(ctx context.Context, tx pgx.Tx, bookID, month string) (map[string]int64, error) {
	rows, err := tx.Query(ctx, `SELECT category_id::text, amount_minor
		FROM ledger_budget_plans
		WHERE book_id = $1::uuid AND month = ($2 || '-01')::date`, bookID, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := make(map[string]int64)
	for rows.Next() {
		var catID string
		var amount int64
		if err := rows.Scan(&catID, &amount); err != nil {
			return nil, err
		}
		plans[catID] = amount
	}
	return plans, rows.Err()
}

func budgetPlansForRange(ctx context.Context, tx pgx.Tx, bookID, firstMonth, lastMonth string) (map[string]map[string]int64, error) {
	rows, err := tx.Query(ctx, `SELECT to_char(month, 'YYYY-MM'), category_id::text, amount_minor
		FROM ledger_budget_plans
		WHERE book_id = $1::uuid
			AND month >= ($2 || '-01')::date
			AND month <= ($3 || '-01')::date
		ORDER BY month, category_id`, bookID, firstMonth, lastMonth)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]map[string]int64)
	for rows.Next() {
		var month, catID string
		var amount int64
		if err := rows.Scan(&month, &catID, &amount); err != nil {
			return nil, err
		}
		if out[month] == nil {
			out[month] = make(map[string]int64)
		}
		out[month][catID] = amount
	}
	return out, rows.Err()
}

type budgetPlanWrite struct {
	ID          string
	BookID      string
	Month       string
	CategoryID  string
	AmountMinor int64
}

func upsertBudgetPlan(ctx context.Context, tx pgx.Tx, row budgetPlanWrite) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger_budget_plans (id, book_id, month, category_id, amount_minor)
		VALUES ($1::uuid, $2::uuid, ($3 || '-01')::date, $4::uuid, $5)
		ON CONFLICT (book_id, month, category_id)
		DO UPDATE SET amount_minor = EXCLUDED.amount_minor, updated_at = clock_timestamp()`,
		row.ID, row.BookID, row.Month, row.CategoryID, row.AmountMinor)
	return err
}

func deleteBudgetPlan(ctx context.Context, tx pgx.Tx, bookID, month, categoryID string) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM ledger_budget_plans
		WHERE book_id = $1::uuid AND month = ($2 || '-01')::date AND category_id = $3::uuid`,
		bookID, month, categoryID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func clearBudgetPlansForMonth(ctx context.Context, tx pgx.Tx, bookID, month string) (int, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM ledger_budget_plans
		WHERE book_id = $1::uuid AND month = ($2 || '-01')::date`,
		bookID, month)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}
