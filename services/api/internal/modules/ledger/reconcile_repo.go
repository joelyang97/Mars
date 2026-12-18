package ledger

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

type SnapshotTransaction struct {
	Transaction
	ImportReferences map[string]string `json:"importReferences,omitempty"`
	Reconciled       bool              `json:"reconciled"`
	HasRefunds       bool              `json:"hasRefunds"`
	InRange          bool              `json:"inRange"`
}

func reconcileSnapshotTransactions(ctx context.Context, tx pgx.Tx, bookID, accountID, startDate, endDate string) ([]SnapshotTransaction, error) {
	rows, err := tx.Query(ctx, `SELECT `+transactionColumns+`,
			t.import_references,
			EXISTS (SELECT 1 FROM ledger_transaction_reconciliations r
				WHERE r.book_id = t.book_id AND r.transaction_id = t.id AND r.account_id = $2::uuid),
			EXISTS (SELECT 1 FROM ledger_transactions rf
				WHERE rf.book_id = t.book_id AND rf.original_expense_id = t.id),
			(t.day BETWEEN $3::text::date AND $4::text::date)
		FROM ledger_transactions t
		WHERE t.book_id = $1::uuid
			AND $2::uuid IN (t.account_id, t.from_account_id, t.to_account_id)
			AND t.day BETWEEN $3::text::date - 3 AND $4::text::date + 3
		ORDER BY t.day DESC, t.created_at DESC, t.id DESC`,
		bookID, accountID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SnapshotTransaction, 0)
	for rows.Next() {
		var st SnapshotTransaction
		var rawRefs []byte
		err := rows.Scan(
			&st.ID, &st.Kind, &st.Date, &st.AmountMinor, &st.AccountID, &st.CategoryID, &st.Note, &st.Version, &st.CreatedAt,
			&st.FromAccountID, &st.ToAccountID, &st.OriginalExpenseID, &st.Currency, &st.ExchangeRate, &st.DebitAmountMinor,
			&st.ReconciledAccountIDs,
			&rawRefs, &st.Reconciled, &st.HasRefunds, &st.InRange,
		)
		if err != nil {
			return nil, err
		}
		st.CreatedAt = st.CreatedAt.UTC()
		if len(st.ReconciledAccountIDs) == 0 {
			st.ReconciledAccountIDs = nil
		}
		if len(rawRefs) > 0 {
			var refs map[string]string
			if err := json.Unmarshal(rawRefs, &refs); err != nil {
				return nil, err
			}
			if len(refs) > 0 {
				st.ImportReferences = refs
			}
		}
		items = append(items, st)
	}
	return items, rows.Err()
}

const reconciliationColumns = `
	r.id::text, COALESCE(r.batch_id::text, ''), r.account_id::text, r.source, r.scope,
	to_char(r.start_date, 'YYYY-MM-DD'), to_char(r.end_date, 'YYYY-MM-DD'),
	r.book_balance_minor, r.statement_balance_minor, r.difference_minor,
	r.matched_count, r.created_count, r.updated_count, r.deleted_count, r.linked_count, r.kept_extra_count,
	r.note, r.created_at`

func scanReconciliation(row pgx.Row) (Reconciliation, error) {
	var r Reconciliation
	err := row.Scan(
		&r.ID, &r.BatchID, &r.AccountID, &r.Source, &r.Scope,
		&r.StartDate, &r.EndDate,
		&r.BookBalanceMinor, &r.StatementBalanceMinor, &r.DifferenceMinor,
		&r.MatchedCount, &r.CreatedCount, &r.UpdatedCount, &r.DeletedCount, &r.LinkedCount, &r.KeptExtraCount,
		&r.Note, &r.CreatedAt,
	)
	r.CreatedAt = r.CreatedAt.UTC()
	return r, rowError(err)
}

func reconciliationsForBook(ctx context.Context, tx pgx.Tx, bookID, accountID string, limit int) ([]Reconciliation, error) {
	rows, err := tx.Query(ctx, `SELECT `+reconciliationColumns+`
		FROM ledger_reconciliations r
		WHERE r.book_id = $1::uuid AND (NULLIF($2, '')::uuid IS NULL OR r.account_id = NULLIF($2, '')::uuid)
		ORDER BY r.end_date DESC, r.created_at DESC, r.id DESC
		LIMIT $3`, bookID, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]Reconciliation, 0)
	for rows.Next() {
		r, err := scanReconciliation(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func insertReconciliation(ctx context.Context, tx pgx.Tx, bookID string, rec Reconciliation) (Reconciliation, error) {
	return scanReconciliation(tx.QueryRow(ctx, `INSERT INTO ledger_reconciliations AS r
		(id, book_id, batch_id, account_id, source, scope, start_date, end_date,
		 book_balance_minor, statement_balance_minor, difference_minor,
		 matched_count, created_count, updated_count, deleted_count, linked_count, kept_extra_count, note)
		VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4::uuid, $5, $6, $7::text::date, $8::text::date,
		 $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		RETURNING `+reconciliationColumns,
		rec.ID, bookID, rec.BatchID, rec.AccountID, rec.Source, rec.Scope, rec.StartDate, rec.EndDate,
		rec.BookBalanceMinor, rec.StatementBalanceMinor, rec.DifferenceMinor,
		rec.MatchedCount, rec.CreatedCount, rec.UpdatedCount, rec.DeletedCount, rec.LinkedCount, rec.KeptExtraCount, rec.Note))
}

func markTransactionsReconciled(ctx context.Context, tx pgx.Tx, bookID, accountID, reconciliationID string, txIDs []string) error {
	if len(txIDs) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO ledger_transaction_reconciliations (book_id, transaction_id, account_id, reconciliation_id)
		SELECT $1::uuid, id, $2::uuid, $3::uuid FROM unnest($4::uuid[]) AS id
		ON CONFLICT (book_id, transaction_id, account_id) DO NOTHING`,
		bookID, accountID, reconciliationID, txIDs)
	return err
}

func clearTransactionReconciliations(ctx context.Context, tx pgx.Tx, bookID, txID string, accountIDs []string) error {
	if len(accountIDs) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `DELETE FROM ledger_transaction_reconciliations
		WHERE book_id = $1::uuid AND transaction_id = $2::uuid AND account_id = ANY($3::uuid[])`,
		bookID, txID, accountIDs)
	return err
}
