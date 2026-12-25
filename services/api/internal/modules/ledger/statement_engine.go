package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/joelabx/mars/services/api/internal/errs"
)

const maxImportRows = 75

type statementChange struct {
	action string // "create" | "update" | "link" | "delete"
	row    ImportRow
	old    Transaction
	next   Transaction
}

type statementApplyResult struct {
	Created      int
	Updated      int
	Deleted      int
	Linked       int
	TouchedTxIDs []string
	AccountTxIDs map[string][]string
}

type importRefundRoom struct {
	limit int64
	used  int64
}

func isImportHash(value string) bool {
	if len(value) != sha256.Size*2 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validateStatementRows(rows []ImportRow) error {
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if !isImportHash(row.Key) || !isImportHash(row.Digest) ||
			row.OriginalKey != "" && !isImportHash(row.OriginalKey) || seen[row.Key] {
			return validation("账单流水标识无效或重复")
		}
		seen[row.Key] = true
		switch row.Action {
		case "", "create":
			if row.TargetID != "" || row.ExpectedVersion != 0 {
				return validation("新增流水不能指定已有记录")
			}
		case "link", "update":
			if _, err := canonicalID(row.TargetID); err != nil {
				return err
			}
			if row.ExpectedVersion < 1 || row.ExpectedVersion > maxMinor {
				return validation("流水版本无效")
			}
		default:
			return validation("流水处理方式无效")
		}
	}
	return nil
}

func touchedAccountIDs(entries ...Transaction) []string {
	seen := make(map[string]bool)
	ids := make([]string, 0, len(entries)*2)
	for _, entry := range entries {
		for _, id := range []string{entry.AccountID, entry.FromAccountID, entry.ToAccountID} {
			if id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func transactionTouchesAccount(t Transaction, accountID string) bool {
	return t.AccountID == accountID || t.FromAccountID == accountID || t.ToAccountID == accountID
}

func rowInputTouchesAccount(in TransactionInput, accountID string) bool {
	return in.AccountID == accountID || in.FromAccountID == accountID || in.ToAccountID == accountID
}

func equalImportPosting(a, b Transaction) bool {
	return a.Date == b.Date && a.Kind == b.Kind && a.AmountMinor == b.AmountMinor && a.AccountID == b.AccountID &&
		a.FromAccountID == b.FromAccountID && a.ToAccountID == b.ToAccountID &&
		a.OriginalExpenseID == b.OriginalExpenseID && a.Currency == b.Currency && a.DebitAmountMinor == b.DebitAmountMinor &&
		a.ExchangeRate == b.ExchangeRate
}

func importPostingDelta(t Transaction, fn func(string, int64)) {
	switch t.Kind {
	case "transfer":
		debit := t.DebitAmountMinor
		if debit == 0 {
			debit = t.AmountMinor
		}
		fn(t.FromAccountID, -debit)
		fn(t.ToAccountID, t.AmountMinor)
	case "expense":
		fn(t.AccountID, -t.AmountMinor)
	case "income", "refund":
		fn(t.AccountID, t.AmountMinor)
	}
}

func checkImportRefundRoom(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
	change statementChange,
	originals map[string]Transaction,
	rooms map[string]importRefundRoom,
	deletedRefunds map[string]int64,
) (bool, error) {
	id := change.next.OriginalExpenseID
	key := id
	if id == uuid.Nil.String() {
		key = change.row.OriginalKey
	}
	room, found := rooms[key]
	if !found {
		if id == uuid.Nil.String() {
			room.limit = originals[key].AmountMinor
		} else {
			original, ok := originals[id]
			if !ok {
				var err error
				original, err = findTransaction(ctx, tx, bookID, id)
				if err != nil {
					return false, err
				}
			}
			room.limit = original.AmountMinor
			refunds, err := refundsForExpense(ctx, tx, bookID, id)
			if err != nil {
				return false, err
			}
			for _, refund := range refunds {
				room.used += refund.AmountMinor
			}
			if deletedRefunds != nil {
				room.used -= deletedRefunds[id]
			}
		}
	}
	room.used += change.next.AmountMinor - change.old.AmountMinor
	if room.used > room.limit {
		return false, nil
	}
	rooms[key] = room
	return true, nil
}

func reviewStatementRow(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
	row ImportRow,
	today string,
	originals map[string]Transaction,
	allowManualUpdate bool,
) (p ImportRowPreview, change *statementChange, err error) {
	p.Key = row.Key
	p.Status = "blocked"
	old, _, err := findImportReference(ctx, tx, bookID, row.Key)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return p, nil, err
	}
	if old.ID != "" && old.Kind != row.Input.Kind {
		p.Existing, p.Issue = &old, "kind_changed"
		return p, nil, nil
	}
	manualUpdateTarget := false
	if old.ID == "" && row.Action == "update" {
		if !allowManualUpdate {
			p.Issue = "missing_target"
			return p, nil, nil
		}
		target, findErr := findTransaction(ctx, tx, bookID, row.TargetID)
		if findErr != nil {
			if errors.Is(findErr, ErrNotFound) {
				p.Issue = "missing_target"
				return p, nil, nil
			}
			return p, nil, findErr
		}
		if target.Version != row.ExpectedVersion {
			p.Existing, p.Issue = &target, "missing_target"
			return p, nil, nil
		}
		if target.Kind != row.Input.Kind {
			p.Existing, p.Issue = &target, "kind_changed"
			return p, nil, nil
		}
		old = target
		manualUpdateTarget = true
	}
	in := row.Input
	var pendingOriginal *Transaction
	if in.Kind == "refund" && in.OriginalExpenseID == "" {
		switch {
		case old.ID != "":
			in.OriginalExpenseID = old.OriginalExpenseID
		case row.OriginalKey != "":
			if parent, ok := originals[row.OriginalKey]; ok {
				in.OriginalExpenseID = parent.ID
				if parent.ID == "" {
					in.OriginalExpenseID = uuid.Nil.String()
					pendingOriginal = &parent
				}
			} else {
				parent, _, err := findImportReference(ctx, tx, bookID, row.OriginalKey)
				if err != nil && !errors.Is(err, ErrNotFound) {
					return p, nil, err
				}
				in.OriginalExpenseID = parent.ID
			}
		}
		if in.OriginalExpenseID == "" && validDay(in.Date) && in.AmountMinor > 0 && in.AmountMinor <= maxMinor {
			if _, err := canonicalID(in.AccountID); err == nil {
				p.Originals, err = importRefundOriginals(ctx, tx, bookID, row)
				if err != nil {
					return p, nil, err
				}
			}
			p.Issue = "refund_original"
			return p, nil, nil
		}
	}
	if old.ID != "" {
		if !manualUpdateTarget || old.Note != "" {
			in.Note = old.Note
		}
		if in.Kind == "income" || in.Kind == "expense" {
			in.CategoryID = old.CategoryID
		}
	}
	in, err = normalizeTransaction(in, today)
	if err != nil {
		p.Issue = "invalid_fields"
		return p, nil, nil
	}
	row.Input = in
	if original, ok := originals[in.OriginalExpenseID]; ok && in.Kind == "refund" {
		pendingOriginal = &original
	}
	next := Transaction{TransactionInput: in}
	for _, id := range []string{in.AccountID, in.FromAccountID, in.ToAccountID} {
		if id == "" {
			continue
		}
		a, err := findAccountMetadata(ctx, tx, bookID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				p.Issue = "invalid_fields"
				return p, nil, nil
			}
			return p, nil, err
		}
		if in.Date < a.OpeningDate {
			p.Issue = "before_opening"
			return p, nil, nil
		}
	}
	if old.ID == "" && row.Action != "create" {
		if pendingOriginal == nil || pendingOriginal.ID != "" {
			p.Candidates, err = importCandidates(ctx, tx, bookID, row)
			if err != nil {
				return p, nil, err
			}
		}
		if row.Action == "link" {
			for _, candidate := range p.Candidates {
				if candidate.ID == row.TargetID && candidate.Version == row.ExpectedVersion {
					p.Status, p.Ready, p.Existing = "link", true, &candidate
					return p, &statementChange{action: "link", row: row, old: candidate, next: candidate}, nil
				}
			}
			p.Issue = "missing_target"
			return p, nil, nil
		}
		if len(p.Candidates) > 0 {
			p.Status = "match"
			return p, nil, nil
		}
	}
	switch {
	case pendingOriginal != nil:
		if old.ID != "" {
			err = validateTransactionUpdate(old, in)
			next.ID = old.ID
		}
		if err == nil {
			err = validateRefundReference(ctx, tx, bookID, &next, old, *pendingOriginal)
		}
	case old.ID != "":
		next, err = prepareTransactionUpdate(ctx, tx, bookID, old, in)
	default:
		err = validateTransactionRefs(ctx, tx, bookID, &next, Transaction{})
	}
	if err != nil {
		var known *errs.Error
		if errors.Is(err, ErrNotFound) || errors.As(err, &known) {
			p.Issue = "ledger_rules"
			return p, nil, nil
		}
		return p, nil, err
	}
	if (old.ID == "" || manualUpdateTarget) && validateNoteLength(in.Note) != nil {
		p.Issue = "invalid_fields"
		return p, nil, nil
	}
	if row.Currency != next.Currency {
		p.Issue = "currency"
		return p, nil, nil
	}
	if old.ID != "" {
		p.Existing = &old
		if equalImportPosting(old, next) {
			if manualUpdateTarget {
				p.Status, p.Ready = "link", true
				return p, &statementChange{action: "link", row: row, old: old, next: old}, nil
			}
			p.Status = "duplicate"
			return p, nil, nil
		}
		p.Status = "update"
		p.Ready = row.Action == "update" && row.TargetID == old.ID && row.ExpectedVersion == old.Version
		return p, &statementChange{action: "update", row: row, old: old, next: next}, nil
	}
	p.Status, p.Ready = "new", true
	return p, &statementChange{action: "create", row: row, next: next}, nil
}

func computeBalanceImpacts(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
	closing *ImportClosingBalance,
	changes []statementChange,
) ([]ImportAccountImpact, *ImportReconciliation, error) {
	deltas := make(map[string]int64)
	var closingDelta int64
	for _, change := range changes {
		importPostingDelta(change.old, func(id string, amount int64) {
			deltas[id] -= amount
			if closing != nil && id == closing.AccountID && change.old.Date <= closing.Date {
				closingDelta -= amount
			}
		})
		importPostingDelta(change.next, func(id string, amount int64) {
			deltas[id] += amount
			if closing != nil && id == closing.AccountID && change.next.Date <= closing.Date {
				closingDelta += amount
			}
		})
	}
	balances := make([]ImportAccountImpact, 0, len(deltas))
	accounts, err := accountsForBook(ctx, tx, bookID)
	if err != nil {
		return nil, nil, err
	}
	var reconciliation *ImportReconciliation
	for _, account := range accounts {
		if delta, included := deltas[account.ID]; included {
			after := account.BalanceMinor + delta
			if after < -maxMinor || after > maxMinor {
				return nil, nil, amountOutOfRange()
			}
			balances = append(balances, ImportAccountImpact{account.ID, account.Currency, account.BalanceMinor, after})
		}
		if closing != nil && account.ID == closing.AccountID && closing.Date >= account.OpeningDate {
			before, err := accountBalanceOn(ctx, tx, bookID, account.ID, closing.Date)
			if err != nil {
				return nil, nil, err
			}
			if before == nil || *before+closingDelta < -maxMinor || *before+closingDelta > maxMinor {
				return nil, nil, amountOutOfRange()
			}
			reconciliation = &ImportReconciliation{*closing, *before + closingDelta}
		}
	}
	return balances, reconciliation, nil
}

func sortStatementChanges(changes []statementChange) []statementChange {
	ordered := slices.Clone(changes)
	rank := func(c statementChange) int {
		switch c.action {
		case "delete":
			if c.old.Kind == "refund" {
				return 0
			}
			return 1
		case "update":
			if c.next.Kind == "refund" {
				return 3
			}
			return 2
		case "create":
			if c.next.Kind == "refund" {
				return 5
			}
			return 4
		case "link":
			return 6
		default:
			return 7
		}
	}
	slices.SortStableFunc(ordered, func(a, b statementChange) int {
		return rank(a) - rank(b)
	})
	return ordered
}

func applyStatementChanges(ctx context.Context, tx pgx.Tx, bookID string, book Book, changes []statementChange) (statementApplyResult, error) {
	result := statementApplyResult{AccountTxIDs: make(map[string][]string)}
	if len(changes) == 0 {
		return result, nil
	}
	ordered := sortStatementChanges(changes)
	created := make(map[string]string)
	written := make([]Transaction, 0, len(ordered))
	recordTouched := func(entry Transaction) {
		result.TouchedTxIDs = append(result.TouchedTxIDs, entry.ID)
		for _, acctID := range touchedAccountIDs(entry) {
			result.AccountTxIDs[acctID] = append(result.AccountTxIDs[acctID], entry.ID)
		}
	}
	for _, change := range ordered {
		switch change.action {
		case "delete":
			if change.old.Kind == "expense" {
				refunds, err := refundsForExpense(ctx, tx, bookID, change.old.ID)
				if err != nil {
					return result, err
				}
				if len(refunds) > 0 {
					return result, conflict("ledger_refund_conflict", "请先处理这笔支出的关联退款")
				}
			}
			if err := deleteTransaction(ctx, tx, bookID, change.old.ID); err != nil {
				return result, err
			}
			result.Deleted++
		case "update":
			entry, err := prepareTransactionUpdate(ctx, tx, bookID, change.old, change.next.TransactionInput)
			if err != nil {
				return result, err
			}
			if !equalImportPosting(change.old, entry) {
				if err := clearTransactionReconciliations(ctx, tx, bookID, change.old.ID, touchedAccountIDs(change.old, entry)); err != nil {
					return result, err
				}
			}
			entry, err = updateTransaction(ctx, tx, bookID, entry)
			if err != nil {
				return result, err
			}
			if err := addImportReference(ctx, tx, bookID, entry.ID, change.row.Key, change.row.Digest); err != nil {
				return result, err
			}
			result.Updated++
			written = append(written, entry)
			recordTouched(entry)
		case "create":
			entry := change.next
			entry.ID = uuid.NewString()
			if entry.OriginalExpenseID == uuid.Nil.String() {
				entry.OriginalExpenseID = created[change.row.OriginalKey]
			}
			if err := validateTransactionRefs(ctx, tx, bookID, &entry, Transaction{}); err != nil {
				return result, err
			}
			entry, err := insertTransaction(ctx, tx, bookID, entry)
			if err != nil {
				return result, err
			}
			if err := addImportReference(ctx, tx, bookID, entry.ID, change.row.Key, change.row.Digest); err != nil {
				return result, err
			}
			created[change.row.Key] = entry.ID
			result.Created++
			written = append(written, entry)
			recordTouched(entry)
		case "link":
			if err := addImportReference(ctx, tx, bookID, change.old.ID, change.row.Key, change.row.Digest); err != nil {
				return result, err
			}
			result.Linked++
			recordTouched(change.old)
		}
	}
	if result.Deleted == 0 && len(written) == 0 {
		return result, nil
	}
	if err := validateBalances(ctx, tx, bookID); err != nil {
		return result, err
	}
	type monthCurrency struct{ month, currency string }
	checked := make(map[monthCurrency]bool)
	for _, entry := range written {
		key := monthCurrency{entry.Date[:7], entry.Currency}
		if entry.Kind == "transfer" || checked[key] {
			continue
		}
		if err := validateMonthAmounts(ctx, tx, bookID, key.month, key.currency); err != nil {
			return result, err
		}
		checked[key] = true
	}
	return result, validateBudget(ctx, tx, bookID, book)
}
