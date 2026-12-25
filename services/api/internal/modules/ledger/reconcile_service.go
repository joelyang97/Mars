package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const maxReconcileSpanDays = 366

type Reconciliation struct {
	ID                    string    `json:"id"`
	BatchID               string    `json:"batchId,omitempty"`
	AccountID             string    `json:"accountId"`
	Source                string    `json:"source"`
	Scope                 string    `json:"scope"`
	StartDate             string    `json:"startDate"`
	EndDate               string    `json:"endDate"`
	BookBalanceMinor      int64     `json:"bookBalanceMinor"`
	StatementBalanceMinor *int64    `json:"statementBalanceMinor,omitempty"`
	DifferenceMinor       int64     `json:"differenceMinor"`
	MatchedCount          int       `json:"matchedCount"`
	CreatedCount          int       `json:"createdCount"`
	UpdatedCount          int       `json:"updatedCount"`
	DeletedCount          int       `json:"deletedCount"`
	LinkedCount           int       `json:"linkedCount"`
	KeptExtraCount        int       `json:"keptExtraCount"`
	Note                  string    `json:"note"`
	CreatedAt             time.Time `json:"createdAt"`
}

type ReconciliationList struct {
	Book            Book             `json:"book"`
	Reconciliations []Reconciliation `json:"reconciliations"`
}

type ReconciliationSnapshot struct {
	Book                Book                  `json:"book"`
	Account             Account               `json:"account"`
	StartDate           string                `json:"startDate"`
	EndDate             string                `json:"endDate"`
	OpeningBalanceMinor int64                 `json:"openingBalanceMinor"`
	ClosingBalanceMinor int64                 `json:"closingBalanceMinor"`
	Transactions        []SnapshotTransaction `json:"transactions"`
	LastReconciliation  *Reconciliation       `json:"lastReconciliation,omitempty"`
}

type ReconcileDelete struct {
	TransactionID   string `json:"transactionId"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

type ReconcileBatch struct {
	BatchID               string            `json:"batchId,omitempty"`
	AccountID             string            `json:"accountId"`
	Source                string            `json:"source"`
	Scope                 string            `json:"scope"`
	StartDate             string            `json:"startDate"`
	EndDate               string            `json:"endDate"`
	StatementBalanceMinor *int64            `json:"statementBalanceMinor,omitempty"`
	Rows                  []ImportRow       `json:"rows"`
	Deletes               []ReconcileDelete `json:"deletes"`
	ReconcileIDs          []string          `json:"reconcileIds,omitempty"`
	MarkAllInRange        bool              `json:"markAllInRange,omitempty"`
	ExcludeReconcileIDs   []string          `json:"excludeReconcileIds,omitempty"`
	MatchedCount          int               `json:"matchedCount"`
	KeptExtraCount        int               `json:"keptExtraCount"`
	Note                  string            `json:"note,omitempty"`
}

type ReconcileDeletePreview struct {
	TransactionID string `json:"transactionId"`
	Ready         bool   `json:"ready"`
	Issue         string `json:"issue,omitempty"`
}

type ReconcilePreview struct {
	AccountID             string                   `json:"accountId"`
	Rows                  []ImportRowPreview       `json:"rows"`
	Deletes               []ReconcileDeletePreview `json:"deletes"`
	Balances              []ImportAccountImpact    `json:"balances"`
	BeforeBalanceMinor    int64                    `json:"beforeBalanceMinor"`
	AfterBalanceMinor     int64                    `json:"afterBalanceMinor"`
	ProjectedClosingMinor int64                    `json:"projectedClosingMinor"`
	StatementBalanceMinor *int64                   `json:"statementBalanceMinor,omitempty"`
	DifferenceMinor       int64                    `json:"differenceMinor"`
	Ready                 bool                     `json:"ready"`
	Token                 string                   `json:"token"`
}

type ReconcileResult struct {
	Reconciliation Reconciliation `json:"reconciliation"`
	Account        Account        `json:"account"`
}

func validateReconcileRange(startDate, endDate, today string) error {
	if !validDay(startDate) || !validDay(endDate) || startDate > endDate || endDate > today {
		return validation("对账日期区间无效或晚于今天")
	}
	sDay, _ := time.Parse(time.DateOnly, startDate)
	eDay, _ := time.Parse(time.DateOnly, endDate)
	if int(eDay.Sub(sDay).Hours()/24) > maxReconcileSpanDays {
		return validation("单次对账区间不能超过 366 天")
	}
	return nil
}

func dayBefore(day string) string {
	d, _ := time.Parse(time.DateOnly, day)
	return d.AddDate(0, 0, -1).Format(time.DateOnly)
}

func signedOpeningBalance(a Account) int64 {
	if a.Kind == "credit" {
		return -a.OpeningAmountMinor
	}
	return a.OpeningAmountMinor
}

func validateReconcileBatch(batch *ReconcileBatch, today string) error {
	var err error
	batch.AccountID, err = canonicalID(batch.AccountID)
	if err != nil {
		return err
	}
	if batch.BatchID != "" {
		batch.BatchID, err = canonicalID(batch.BatchID)
		if err != nil {
			return err
		}
	}
	batch.Source = strings.TrimSpace(batch.Source)
	if strings.ContainsRune(batch.Source, '\x00') || utf8.RuneCountInString(batch.Source) > 64 {
		return validation("对账来源标识无效")
	}
	if batch.Scope != "full" && batch.Scope != "partial" {
		return validation("对账范围类型须为 full 或 partial")
	}
	if batch.MarkAllInRange && batch.Scope != "full" {
		return validation("部分渠道核对不能自动标记区间内全部流水")
	}
	if err := validateReconcileRange(batch.StartDate, batch.EndDate, today); err != nil {
		return err
	}
	if batch.StatementBalanceMinor != nil && (*batch.StatementBalanceMinor < -maxMinor || *batch.StatementBalanceMinor > maxMinor) {
		return validation("期末余额超出支持的金额范围")
	}
	if len(batch.Rows)+len(batch.Deletes) > maxImportRows {
		return validation("单次对账确认最多包含 75 笔变更流水，请先分批导入新增流水")
	}
	if err := validateStatementRows(batch.Rows); err != nil {
		return err
	}
	seenDeletes := make(map[string]bool, len(batch.Deletes))
	for i := range batch.Deletes {
		id, err := canonicalID(batch.Deletes[i].TransactionID)
		if err != nil {
			return err
		}
		if seenDeletes[id] {
			return validation("待删除流水标识重复")
		}
		if batch.Deletes[i].ExpectedVersion < 1 || batch.Deletes[i].ExpectedVersion > maxMinor {
			return validation("流水版本无效")
		}
		seenDeletes[id] = true
		batch.Deletes[i].TransactionID = id
	}
	normalizeIDList := func(ids []string) ([]string, error) {
		if len(ids) == 0 {
			return nil, nil
		}
		seen := make(map[string]bool, len(ids))
		out := make([]string, 0, len(ids))
		for _, raw := range ids {
			id, err := canonicalID(raw)
			if err != nil {
				return nil, err
			}
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return out, nil
	}
	if batch.ReconcileIDs, err = normalizeIDList(batch.ReconcileIDs); err != nil {
		return err
	}
	if batch.ExcludeReconcileIDs, err = normalizeIDList(batch.ExcludeReconcileIDs); err != nil {
		return err
	}
	if batch.MatchedCount < 0 || batch.KeptExtraCount < 0 {
		return validation("对账统计笔数无效")
	}
	batch.Note = strings.TrimSpace(batch.Note)
	if strings.ContainsRune(batch.Note, '\x00') || utf8.RuneCountInString(batch.Note) > 500 {
		return validation("对账备注无效或超过 500 个字符")
	}
	return nil
}

func (s *Service) Reconciliations(ctx context.Context, userID, accountID string, limit int) (ReconciliationList, error) {
	if accountID != "" {
		var err error
		accountID, err = canonicalID(accountID)
		if err != nil {
			return ReconciliationList{}, err
		}
	}
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 50 {
		return ReconciliationList{}, validation("每页条数须介于 1 和 50")
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (ReconciliationList, error) {
		result := ReconciliationList{Book: s.book(), Reconciliations: make([]Reconciliation, 0)}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			if accountID != "" {
				return result, ErrNotFound
			}
			return result, nil
		}
		if err != nil {
			return result, err
		}
		result.Book.Initialized = true
		if accountID != "" {
			if _, err := findAccount(ctx, tx, bookID, accountID); err != nil {
				return result, err
			}
		}
		result.Reconciliations, err = reconciliationsForBook(ctx, tx, bookID, accountID, limit)
		return result, err
	})
}

func (s *Service) ReconciliationSnapshot(ctx context.Context, userID, accountID, startDate, endDate string) (ReconciliationSnapshot, error) {
	accountID, err := canonicalID(accountID)
	if err != nil {
		return ReconciliationSnapshot{}, err
	}
	book := s.book()
	if err := validateReconcileRange(startDate, endDate, book.Today); err != nil {
		return ReconciliationSnapshot{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (ReconciliationSnapshot, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return ReconciliationSnapshot{}, err
		}
		book.Initialized = true
		account, err := findAccount(ctx, tx, bookID, accountID)
		if err != nil {
			return ReconciliationSnapshot{}, err
		}
		if startDate < account.OpeningDate {
			return ReconciliationSnapshot{}, validation("对账起始日不能早于账户期初日期")
		}
		var openingMinor int64
		if startDate == account.OpeningDate {
			openingMinor = signedOpeningBalance(account)
		} else {
			prev, err := accountBalanceOn(ctx, tx, bookID, accountID, dayBefore(startDate))
			if err != nil {
				return ReconciliationSnapshot{}, err
			}
			if prev == nil {
				return ReconciliationSnapshot{}, amountOutOfRange()
			}
			openingMinor = *prev
		}
		closing, err := accountBalanceOn(ctx, tx, bookID, accountID, endDate)
		if err != nil {
			return ReconciliationSnapshot{}, err
		}
		if closing == nil {
			return ReconciliationSnapshot{}, amountOutOfRange()
		}
		txs, err := reconcileSnapshotTransactions(ctx, tx, bookID, accountID, startDate, endDate)
		if err != nil {
			return ReconciliationSnapshot{}, err
		}
		recent, err := reconciliationsForBook(ctx, tx, bookID, accountID, 1)
		if err != nil {
			return ReconciliationSnapshot{}, err
		}
		var lastRec *Reconciliation
		if len(recent) > 0 {
			lastRec = &recent[0]
		}
		return ReconciliationSnapshot{
			Book:                book,
			Account:             account,
			StartDate:           startDate,
			EndDate:             endDate,
			OpeningBalanceMinor: openingMinor,
			ClosingBalanceMinor: *closing,
			Transactions:        txs,
			LastReconciliation:  lastRec,
		}, nil
	})
}

func (s *Service) PreviewReconciliation(ctx context.Context, userID string, batch ReconcileBatch) (ReconcilePreview, error) {
	today := s.book().Today
	if err := validateReconcileBatch(&batch, today); err != nil {
		return ReconcilePreview{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (ReconcilePreview, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return ReconcilePreview{}, err
		}
		preview, _, _, err := reviewReconciliation(ctx, tx, bookID, batch, today)
		return preview, err
	})
}

func (s *Service) CommitReconciliation(ctx context.Context, userID, operationID, token string, batch ReconcileBatch) (ReconcileResult, error) {
	book := s.book()
	if err := validateReconcileBatch(&batch, book.Today); err != nil {
		return ReconcileResult{}, err
	}
	operationID, err := canonicalID(operationID)
	if err != nil {
		return ReconcileResult{}, err
	}
	if !isImportHash(token) {
		return ReconcileResult{}, validation("请先预览对账结果")
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (ReconcileResult, error) {
		input := struct {
			Token string
			Batch ReconcileBatch
		}{token, batch}
		return runBookOperation(ctx, tx, bookID, operationID, input, func() (ReconcileResult, error) {
			preview, changes, markIDs, err := reviewReconciliation(ctx, tx, bookID, batch, book.Today)
			if err != nil {
				return ReconcileResult{}, err
			}
			if token != preview.Token {
				return ReconcileResult{}, conflict("ledger_reconcile_stale", "账本或对账选择已有变化，请重新预览")
			}
			if !preview.Ready {
				return ReconcileResult{}, validation("存在尚未解决的阻塞项，请先核对后再提交")
			}
			applied, err := applyStatementChanges(ctx, tx, bookID, book, changes)
			if err != nil {
				return ReconcileResult{}, err
			}
			closingAfter, err := accountBalanceOn(ctx, tx, bookID, batch.AccountID, batch.EndDate)
			if err != nil {
				return ReconcileResult{}, err
			}
			if closingAfter == nil {
				return ReconcileResult{}, amountOutOfRange()
			}
			var diffMinor int64
			if batch.StatementBalanceMinor != nil {
				diffMinor = *closingAfter - *batch.StatementBalanceMinor
				if diffMinor < -maxMinor || diffMinor > maxMinor {
					return ReconcileResult{}, amountOutOfRange()
				}
			}
			rec := Reconciliation{
				ID:                    uuid.NewString(),
				BatchID:               batch.BatchID,
				AccountID:             batch.AccountID,
				Source:                batch.Source,
				Scope:                 batch.Scope,
				StartDate:             batch.StartDate,
				EndDate:               batch.EndDate,
				BookBalanceMinor:      *closingAfter,
				StatementBalanceMinor: batch.StatementBalanceMinor,
				DifferenceMinor:       diffMinor,
				MatchedCount:          batch.MatchedCount,
				CreatedCount:          applied.Created,
				UpdatedCount:          applied.Updated,
				DeletedCount:          applied.Deleted,
				LinkedCount:           applied.Linked,
				KeptExtraCount:        batch.KeptExtraCount,
				Note:                  batch.Note,
			}
			rec, err = insertReconciliation(ctx, tx, bookID, rec)
			if err != nil {
				return ReconcileResult{}, err
			}
			finalMarkSet := make(map[string]bool, len(markIDs)+len(applied.AccountTxIDs[batch.AccountID]))
			for _, id := range markIDs {
				finalMarkSet[id] = true
			}
			for _, id := range applied.AccountTxIDs[batch.AccountID] {
				finalMarkSet[id] = true
			}
			finalMarkIDs := make([]string, 0, len(finalMarkSet))
			for id := range finalMarkSet {
				finalMarkIDs = append(finalMarkIDs, id)
			}
			slices.Sort(finalMarkIDs)
			if err := markTransactionsReconciled(ctx, tx, bookID, batch.AccountID, rec.ID, finalMarkIDs); err != nil {
				return ReconcileResult{}, err
			}
			account, err := findAccount(ctx, tx, bookID, batch.AccountID)
			if err != nil {
				return ReconcileResult{}, err
			}
			return ReconcileResult{Reconciliation: rec, Account: account}, nil
		})
	})
}

func reviewReconciliation(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
	batch ReconcileBatch,
	today string,
) (ReconcilePreview, []statementChange, []string, error) {
	account, err := findAccount(ctx, tx, bookID, batch.AccountID)
	if err != nil {
		return ReconcilePreview{}, nil, nil, err
	}
	if batch.StartDate < account.OpeningDate {
		return ReconcilePreview{}, nil, nil, validation("对账起始日不能早于账户期初日期")
	}
	closingBefore, err := accountBalanceOn(ctx, tx, bookID, batch.AccountID, batch.EndDate)
	if err != nil {
		return ReconcilePreview{}, nil, nil, err
	}
	if closingBefore == nil {
		return ReconcilePreview{}, nil, nil, amountOutOfRange()
	}
	snapshotTxs, err := reconcileSnapshotTransactions(ctx, tx, bookID, batch.AccountID, batch.StartDate, batch.EndDate)
	if err != nil {
		return ReconcilePreview{}, nil, nil, err
	}

	preview := ReconcilePreview{
		AccountID:             batch.AccountID,
		Rows:                  make([]ImportRowPreview, len(batch.Rows)),
		Deletes:               make([]ReconcileDeletePreview, len(batch.Deletes)),
		BeforeBalanceMinor:    account.BalanceMinor,
		AfterBalanceMinor:     account.BalanceMinor,
		ProjectedClosingMinor: *closingBefore,
		StatementBalanceMinor: batch.StatementBalanceMinor,
		Ready:                 true,
	}

	changes := make([]statementChange, 0, len(batch.Rows)+len(batch.Deletes))
	deletingIDs := make(map[string]bool, len(batch.Deletes))
	deletedRefunds := make(map[string]int64)
	deleteOlds := make([]Transaction, len(batch.Deletes))
	for i, del := range batch.Deletes {
		old, findErr := findTransaction(ctx, tx, bookID, del.TransactionID)
		if findErr != nil {
			if errors.Is(findErr, ErrNotFound) {
				preview.Deletes[i] = ReconcileDeletePreview{TransactionID: del.TransactionID, Issue: "missing_target"}
				preview.Ready = false
				continue
			}
			return preview, nil, nil, findErr
		}
		if !transactionTouchesAccount(old, batch.AccountID) {
			preview.Deletes[i] = ReconcileDeletePreview{TransactionID: del.TransactionID, Issue: "wrong_account"}
			preview.Ready = false
			continue
		}
		if old.Version != del.ExpectedVersion {
			preview.Deletes[i] = ReconcileDeletePreview{TransactionID: del.TransactionID, Issue: "missing_target"}
			preview.Ready = false
			continue
		}
		if _, err := findTxBusinessLink(ctx, tx, bookID, old.ID); err == nil {
			preview.Deletes[i] = ReconcileDeletePreview{TransactionID: del.TransactionID, Issue: "business_link"}
			preview.Ready = false
			continue
		} else if !errors.Is(err, ErrNotFound) {
			return preview, nil, nil, err
		}
		deleteOlds[i] = old
		deletingIDs[old.ID] = true
		if old.Kind == "refund" {
			deletedRefunds[old.OriginalExpenseID] += old.AmountMinor
		}
	}
	for i, del := range batch.Deletes {
		old := deleteOlds[i]
		if old.ID == "" {
			continue
		}
		if old.Kind == "expense" {
			refunds, err := refundsForExpense(ctx, tx, bookID, old.ID)
			if err != nil {
				return preview, nil, nil, err
			}
			hasRemainingRefund := false
			for _, refund := range refunds {
				if !deletingIDs[refund.ID] {
					hasRemainingRefund = true
					break
				}
			}
			if hasRemainingRefund {
				preview.Deletes[i] = ReconcileDeletePreview{TransactionID: del.TransactionID, Issue: "has_refunds"}
				preview.Ready = false
				delete(deletingIDs, old.ID)
				continue
			}
		}
		preview.Deletes[i] = ReconcileDeletePreview{TransactionID: del.TransactionID, Ready: true}
		changes = append(changes, statementChange{action: "delete", old: old})
	}

	originals := make(map[string]Transaction)
	refundRooms := make(map[string]importRefundRoom)
	targets := make(map[string]bool)
	for id := range deletingIDs {
		targets[id] = true
	}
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
		if !rowInputTouchesAccount(row.Input, batch.AccountID) {
			preview.Rows[i] = ImportRowPreview{Key: row.Key, Status: "blocked", Issue: "wrong_account"}
			if row.Selected {
				preview.Ready = false
			}
			continue
		}
		p, change, err := reviewStatementRow(ctx, tx, bookID, row, today, originals, true)
		if err != nil {
			return preview, nil, nil, err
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
			allowed, err := checkImportRefundRoom(ctx, tx, bookID, *change, originals, refundRooms, deletedRefunds)
			if err != nil {
				return preview, nil, nil, err
			}
			if !allowed {
				p.Status, p.Issue, p.Ready = "blocked", "refund_limit", false
				change = nil
			}
		}
		preview.Rows[i] = p
		if row.Selected {
			if !p.Ready || change == nil {
				if p.Status != "duplicate" {
					preview.Ready = false
				}
			} else {
				if targetID != "" {
					targets[targetID] = true
				}
				changes = append(changes, *change)
				if change.next.Kind == "expense" {
					originals[row.Key] = change.next
					if change.next.ID != "" {
						originals[change.next.ID] = change.next
					}
				}
			}
		}
	}

	// Build closing projection via shared computeBalanceImpacts.
	closingProbe := &ImportClosingBalance{AccountID: batch.AccountID, Date: batch.EndDate, AmountMinor: 0}
	if batch.StatementBalanceMinor != nil {
		closingProbe.AmountMinor = *batch.StatementBalanceMinor
	}
	balances, recImpact, err := computeBalanceImpacts(ctx, tx, bookID, closingProbe, changes)
	if err != nil {
		return preview, nil, nil, err
	}
	preview.Balances = balances
	for _, b := range balances {
		if b.AccountID == batch.AccountID {
			preview.BeforeBalanceMinor = b.BeforeMinor
			preview.AfterBalanceMinor = b.AfterMinor
		}
	}
	if recImpact != nil {
		preview.ProjectedClosingMinor = recImpact.ProjectedMinor
	}
	if batch.StatementBalanceMinor != nil {
		preview.DifferenceMinor = preview.ProjectedClosingMinor - *batch.StatementBalanceMinor
		if preview.DifferenceMinor < -maxMinor || preview.DifferenceMinor > maxMinor {
			return preview, nil, nil, amountOutOfRange()
		}
	}

	// Resolve which existing transactions should be marked reconciled for this account.
	excludeSet := make(map[string]bool, len(batch.ExcludeReconcileIDs)+len(deletingIDs))
	for _, id := range batch.ExcludeReconcileIDs {
		excludeSet[id] = true
	}
	for id := range deletingIDs {
		excludeSet[id] = true
	}
	markSet := make(map[string]bool)
	if batch.MarkAllInRange {
		for _, st := range snapshotTxs {
			if st.InRange && !excludeSet[st.ID] {
				markSet[st.ID] = true
			}
		}
	}
	snapshotByID := make(map[string]SnapshotTransaction, len(snapshotTxs))
	for _, st := range snapshotTxs {
		snapshotByID[st.ID] = st
	}
	for _, id := range batch.ReconcileIDs {
		if excludeSet[id] {
			continue
		}
		if _, ok := snapshotByID[id]; !ok {
			t, findErr := findTransaction(ctx, tx, bookID, id)
			if findErr != nil {
				return preview, nil, nil, findErr
			}
			if !transactionTouchesAccount(t, batch.AccountID) {
				return preview, nil, nil, validation("已核平流水不属于当前对账账户")
			}
		}
		markSet[id] = true
	}
	markIDs := make([]string, 0, len(markSet))
	for id := range markSet {
		markIDs = append(markIDs, id)
	}
	slices.Sort(markIDs)

	// Bind preview token to exact account state, snapshot versions, batch, and preview output.
	type txStamp struct {
		ID         string            `json:"id"`
		Version    int64             `json:"version"`
		Reconciled bool              `json:"reconciled"`
		Refs       map[string]string `json:"refs,omitempty"`
	}
	stamps := make([]txStamp, len(snapshotTxs))
	for i, st := range snapshotTxs {
		stamps[i] = txStamp{ID: st.ID, Version: st.Version, Reconciled: st.Reconciled, Refs: st.ImportReferences}
	}
	encoded, err := json.Marshal(struct {
		OpeningDate        string
		OpeningAmountMinor int64
		BalanceMinor       int64
		ClosingBefore      int64
		Stamps             []txStamp
		MarkIDs            []string
		Batch              ReconcileBatch
		Preview            ReconcilePreview
	}{account.OpeningDate, account.OpeningAmountMinor, account.BalanceMinor, *closingBefore, stamps, markIDs, batch, preview})
	if err != nil {
		return preview, nil, nil, err
	}
	digest := sha256.Sum256(encoded)
	preview.Token = hex.EncodeToString(digest[:])
	return preview, changes, markIDs, nil
}
