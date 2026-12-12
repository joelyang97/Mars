package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

const maxImportRows = 75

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

type importChange struct {
	action string
	row    ImportRow
	old    Transaction
	next   Transaction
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

func validateImportBatch(batch ImportBatch, today string) error {
	if len(batch.Rows) == 0 || len(batch.Rows) > maxImportRows {
		return validation("每批须包含 1 到 75 笔流水")
	}
	seen := make(map[string]bool, len(batch.Rows))
	for _, row := range batch.Rows {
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
			return applyImport(ctx, tx, bookID, book, changes)
		})
	})
}

func reviewImport(ctx context.Context, tx pgx.Tx, bookID string, batch ImportBatch, today string) (ImportPreview, []importChange, error) {
	preview := ImportPreview{Rows: make([]ImportRowPreview, len(batch.Rows))}
	changes := make([]importChange, 0, len(batch.Rows))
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
		p, change, err := reviewImportRow(ctx, tx, bookID, row, today, originals)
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
			allowed, err := checkImportRefundRoom(ctx, tx, bookID, *change, originals, refundRooms)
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
			}
		}
	}
	if err := previewImportBalances(ctx, tx, bookID, batch.Closing, changes, &preview); err != nil {
		return preview, nil, err
	}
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

func checkImportRefundRoom(ctx context.Context, tx pgx.Tx, bookID string, change importChange, originals map[string]Transaction, rooms map[string]importRefundRoom) (bool, error) {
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
			original, err := findTransaction(ctx, tx, bookID, id)
			if err != nil {
				return false, err
			}
			room.limit = original.AmountMinor
			for _, selected := range originals {
				if selected.ID == id {
					room.limit = selected.AmountMinor
					break
				}
			}
			refunds, err := refundsForExpense(ctx, tx, bookID, id)
			if err != nil {
				return false, err
			}
			for _, refund := range refunds {
				room.used += refund.AmountMinor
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

func reviewImportRow(ctx context.Context, tx pgx.Tx, bookID string, row ImportRow, today string, originals map[string]Transaction) (p ImportRowPreview, change *importChange, err error) {
	p.Key = row.Key
	p.Status = "blocked"
	old, digest, err := findImportReference(ctx, tx, bookID, row.Key)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return p, nil, err
	}
	if old.ID != "" && digest == row.Digest {
		p.Status, p.Existing = "duplicate", &old
		return p, nil, nil
	}
	if old.ID != "" && old.Kind != row.Input.Kind {
		p.Existing, p.Issue = &old, "kind_changed"
		return p, nil, nil
	}
	in := row.Input
	var pendingOriginal *Transaction
	if in.Kind == "refund" && in.OriginalExpenseID == "" {
		switch {
		case old.ID != "":
			in.OriginalExpenseID = old.OriginalExpenseID
		case row.OriginalKey != "":
			parent, _, err := findImportReference(ctx, tx, bookID, row.OriginalKey)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return p, nil, err
			}
			if parent.ID != "" {
				in.OriginalExpenseID = parent.ID
			} else if parent, ok := originals[row.OriginalKey]; ok {
				in.OriginalExpenseID = parent.ID
				if parent.ID == "" {
					in.OriginalExpenseID = uuid.Nil.String()
					pendingOriginal = &parent
				}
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
		in.Note = old.Note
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
	next := Transaction{TransactionInput: in}
	for _, id := range []string{in.AccountID, in.FromAccountID, in.ToAccountID} {
		if id == "" {
			continue
		}
		a, err := findAccount(ctx, tx, bookID, id)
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
	if old.ID == "" && row.Action == "update" {
		p.Issue = "missing_target"
		return p, nil, nil
	}
	if old.ID == "" && row.Action != "create" {
		if pendingOriginal == nil {
			p.Candidates, err = importCandidates(ctx, tx, bookID, row)
			if err != nil {
				return p, nil, err
			}
		}
		if row.Action == "link" {
			for _, candidate := range p.Candidates {
				if candidate.ID == row.TargetID && candidate.Version == row.ExpectedVersion {
					p.Status, p.Ready, p.Existing = "link", true, &candidate
					return p, &importChange{action: "link", row: row, old: candidate, next: candidate}, nil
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
	case old.ID != "":
		next, err = prepareTransactionUpdate(ctx, tx, bookID, old, in)
	case pendingOriginal != nil:
		var a Account
		a, err = accountForTransaction(ctx, tx, bookID, in.AccountID, in.Date, in.AccountID == pendingOriginal.AccountID)
		next.Currency = a.Currency
		if err == nil && (in.Date < pendingOriginal.Date || in.AmountMinor > pendingOriginal.AmountMinor || a.Currency != pendingOriginal.Currency) {
			err = validation("退款与原支出不匹配")
		}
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
	if row.Currency != next.Currency {
		p.Issue = "currency"
		return p, nil, nil
	}
	if old.ID != "" {
		p.Existing = &old
		if equalImportPosting(old, next) {
			p.Status = "duplicate"
			return p, nil, nil
		}
		p.Status = "update"
		p.Ready = row.Action == "update" && row.TargetID == old.ID && row.ExpectedVersion == old.Version
		return p, &importChange{action: "update", row: row, old: old, next: next}, nil
	}
	p.Status, p.Ready = "new", true
	return p, &importChange{action: "create", row: row, next: next}, nil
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

func previewImportBalances(ctx context.Context, tx pgx.Tx, bookID string, closing *ImportClosingBalance, changes []importChange, preview *ImportPreview) error {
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
	preview.Balances = make([]ImportAccountImpact, 0, len(deltas))
	accounts, err := accountsForBook(ctx, tx, bookID)
	if err != nil {
		return err
	}
	for _, account := range accounts {
		if delta, included := deltas[account.ID]; included {
			after := account.BalanceMinor + delta
			if after < -maxMinor || after > maxMinor {
				return amountOutOfRange()
			}
			preview.Balances = append(preview.Balances, ImportAccountImpact{account.ID, account.Currency, account.BalanceMinor, after})
		}
		if closing != nil && account.ID == closing.AccountID && closing.Date >= account.OpeningDate {
			before, err := accountBalanceOn(ctx, tx, bookID, account.ID, closing.Date)
			if err != nil {
				return err
			}
			if before == nil || *before+closingDelta < -maxMinor || *before+closingDelta > maxMinor {
				return amountOutOfRange()
			}
			preview.Reconciliation = &ImportReconciliation{*closing, *before + closingDelta}
		}
	}
	return nil
}

func applyImport(ctx context.Context, tx pgx.Tx, bookID string, book Book, changes []importChange) (ImportResult, error) {
	var result ImportResult
	created := make(map[string]string)
	written := make([]Transaction, 0, len(changes))
	for _, change := range changes {
		entry := change.next
		var err error
		switch change.action {
		case "create":
			entry.ID = uuid.NewString()
			if entry.OriginalExpenseID == uuid.Nil.String() {
				entry.OriginalExpenseID = created[change.row.OriginalKey]
			}
			if err = validateTransactionRefs(ctx, tx, bookID, &entry, Transaction{}); err != nil {
				return result, err
			}
			entry, err = insertTransaction(ctx, tx, bookID, entry)
			created[change.row.Key] = entry.ID
			result.Created++
		case "update":
			entry, err = prepareTransactionUpdate(ctx, tx, bookID, change.old, change.next.TransactionInput)
			if err != nil {
				return result, err
			}
			entry, err = updateTransaction(ctx, tx, bookID, entry)
			result.Updated++
		case "link":
			result.Linked++
		}
		if err != nil {
			return result, err
		}
		if err := addImportReference(ctx, tx, bookID, entry.ID, change.row.Key, change.row.Digest); err != nil {
			return result, err
		}
		if change.action != "link" {
			written = append(written, entry)
		}
	}
	for _, entry := range written {
		if err := validateTransactionAmounts(ctx, tx, bookID, entry); err != nil {
			return result, err
		}
	}
	return result, validateBudget(ctx, tx, bookID, book)
}

func (h *Handler) previewImport(w http.ResponseWriter, r *http.Request, userID string) {
	var batch ImportBatch
	if err := httpx.DecodeJSON(w, r, &batch); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.service.PreviewImport(r.Context(), userID, batch)
	respond(w, r, http.StatusOK, out, err)
}

func (h *Handler) commitImport(w http.ResponseWriter, r *http.Request, userID string) {
	var in struct {
		Batch       ImportBatch `json:"batch"`
		OperationID string      `json:"operationId"`
		Token       string      `json:"token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.service.CommitImport(r.Context(), userID, in.OperationID, in.Token, in.Batch)
	respond(w, r, http.StatusOK, out, err)
}
