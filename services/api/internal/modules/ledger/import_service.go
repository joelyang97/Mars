package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/jackc/pgx/v5"
)

type ImportRow struct {
	Key             string           `json:"key"`
	Digest          string           `json:"digest"`
	Currency        string           `json:"currency"`
	Input           TransactionInput `json:"input"`
	OriginalKey     string           `json:"originalKey,omitempty"`
	Action          string           `json:"action,omitempty"`
	TargetID        string           `json:"targetId,omitempty"`
	ExpectedVersion int64            `json:"expectedVersion,omitempty"`
	Selected        bool             `json:"selected"`
}

type ImportClosingBalance struct {
	AccountID   string `json:"accountId"`
	Date        string `json:"date"`
	AmountMinor int64  `json:"amountMinor"`
}

type ImportBatch struct {
	Rows    []ImportRow           `json:"rows"`
	Closing *ImportClosingBalance `json:"closing,omitempty"`
}

type ImportRowPreview struct {
	Key        string        `json:"key"`
	Status     string        `json:"status"`
	Ready      bool          `json:"ready"`
	Issue      string        `json:"issue,omitempty"`
	Existing   *Transaction  `json:"existing,omitempty"`
	Candidates []Transaction `json:"candidates,omitempty"`
	Originals  []Transaction `json:"originals,omitempty"`
}

type ImportAccountImpact struct {
	AccountID   string `json:"accountId"`
	Currency    string `json:"currency"`
	BeforeMinor int64  `json:"beforeMinor"`
	AfterMinor  int64  `json:"afterMinor"`
}

type ImportReconciliation struct {
	ImportClosingBalance
	ProjectedMinor int64 `json:"projectedMinor"`
}

type ImportPreview struct {
	Rows           []ImportRowPreview    `json:"rows"`
	Balances       []ImportAccountImpact `json:"balances"`
	Reconciliation *ImportReconciliation `json:"reconciliation,omitempty"`
	Token          string                `json:"token"`
}

type ImportResult struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Linked  int `json:"linked"`
}

func validateImportBatch(batch ImportBatch, today string) error {
	if len(batch.Rows) == 0 || len(batch.Rows) > maxImportRows {
		return validation("每批须包含 1 到 75 笔流水")
	}
	if err := validateStatementRows(batch.Rows); err != nil {
		return err
	}
	if batch.Closing != nil {
		if _, err := canonicalID(batch.Closing.AccountID); err != nil {
			return err
		}
		if !validDay(batch.Closing.Date) || batch.Closing.Date > today ||
			batch.Closing.AmountMinor > maxMinor || batch.Closing.AmountMinor < -maxMinor {
			return validation("银行对账日期或金额无效")
		}
	}
	return nil
}

func (s *Service) PreviewImport(ctx context.Context, userID string, batch ImportBatch) (ImportPreview, error) {
	today := s.book().Today
	if err := validateImportBatch(batch, today); err != nil {
		return ImportPreview{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (ImportPreview, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return ImportPreview{}, err
		}
		preview, _, err := reviewImport(ctx, tx, bookID, batch, today)
		return preview, err
	})
}

func (s *Service) CommitImport(ctx context.Context, userID, operationID, token string, batch ImportBatch) (ImportResult, error) {
	book := s.book()
	if err := validateImportBatch(batch, book.Today); err != nil {
		return ImportResult{}, err
	}
	operationID, err := canonicalID(operationID)
	if err != nil {
		return ImportResult{}, err
	}
	if !isImportHash(token) {
		return ImportResult{}, validation("请先预览账单")
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (ImportResult, error) {
		input := struct {
			Token string
			Batch ImportBatch
		}{token, batch}
		return runBookOperation(ctx, tx, bookID, operationID, input, func() (ImportResult, error) {
			preview, changes, err := reviewImport(ctx, tx, bookID, batch, book.Today)
			if err != nil {
				return ImportResult{}, err
			}
			if token != preview.Token {
				return ImportResult{}, conflict("ledger_import_stale", "账本或导入选择已有变化，请重新预览")
			}
			if len(changes) == 0 {
				return ImportResult{}, validation("没有可提交的流水")
			}
			applied, err := applyStatementChanges(ctx, tx, bookID, book, changes)
			return ImportResult{Created: applied.Created, Updated: applied.Updated, Linked: applied.Linked}, err
		})
	})
}

func reviewImport(ctx context.Context, tx pgx.Tx, bookID string, batch ImportBatch, today string) (ImportPreview, []statementChange, error) {
	preview := ImportPreview{Rows: make([]ImportRowPreview, len(batch.Rows))}
	changes := make([]statementChange, 0, len(batch.Rows))
	originals := make(map[string]Transaction)
	refundRooms := make(map[string]importRefundRoom)
	targets := make(map[string]bool)
	order := make([]int, len(batch.Rows))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if batch.Rows[a].Input.Kind == "refund" {
			if batch.Rows[b].Input.Kind != "refund" {
				return 1
			}
		} else if batch.Rows[b].Input.Kind == "refund" {
			return -1
		}
		return 0
	})
	for _, i := range order {
		row := batch.Rows[i]
		p, change, err := reviewStatementRow(ctx, tx, bookID, row, today, originals, false)
		if err != nil {
			return preview, nil, err
		}
		var targetID string
		if change != nil {
			targetID = change.old.ID
		}
		if row.Selected && change != nil && targetID != "" && targets[targetID] {
			p.Status, p.Issue, p.Ready = "blocked", "same_target", false
			change = nil
		}
		if row.Selected && p.Ready && change != nil && change.next.Kind == "refund" && change.action != "link" {
			allowed, err := checkImportRefundRoom(ctx, tx, bookID, *change, originals, refundRooms, nil)
			if err != nil {
				return preview, nil, err
			}
			if !allowed {
				p.Status, p.Issue, p.Ready = "blocked", "refund_limit", false
				change = nil
			}
		}
		preview.Rows[i] = p
		if row.Selected && p.Ready && change != nil {
			targets[targetID] = targetID != ""
			changes = append(changes, *change)
			if change.next.Kind == "expense" {
				originals[row.Key] = change.next
				if change.next.ID != "" {
					originals[change.next.ID] = change.next
				}
			}
		}
	}
	balances, reconciliation, err := computeBalanceImpacts(ctx, tx, bookID, batch.Closing, changes)
	if err != nil {
		return preview, nil, err
	}
	preview.Balances = balances
	preview.Reconciliation = reconciliation
	encoded, err := json.Marshal(struct {
		Batch   ImportBatch
		Preview ImportPreview
	}{batch, preview})
	if err != nil {
		return preview, nil, err
	}
	digest := sha256.Sum256(encoded)
	preview.Token = hex.EncodeToString(digest[:])
	return preview, changes, nil
}
