package ledger

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func loadBudgetHistory(ctx context.Context, tx pgx.Tx, bookID string, budget Budget) (budgetHistory, error) {
	var h budgetHistory
	var err error
	h.openings, err = budgetOpenings(ctx, tx, bookID, budget.AsOfDate)
	if err != nil {
		return h, err
	}
	h.categories, err = categoriesForBook(ctx, tx, bookID, "expense", true)
	if err != nil {
		return h, err
	}
	h.transactions, err = budgetTransactions(ctx, tx, bookID, budget.AsOfDate)
	if err != nil {
		return h, err
	}
	h.movements, err = budgetMovements(ctx, tx, bookID, budget.Month)
	if err != nil {
		return h, err
	}
	h.linkOverrides, err = budgetLinkOverrides(ctx, tx, bookID)
	return h, err
}

func readBudget(ctx context.Context, tx pgx.Tx, bookID string, budget Budget) (Budget, error) {
	budget.Book.Initialized = true
	h, err := loadBudgetHistory(ctx, tx, bookID, budget)
	if err != nil {
		return Budget{}, err
	}
	result, _, err := h.calculate(budget, "")
	return result, err
}

func validateBudget(ctx context.Context, tx pgx.Tx, bookID string, book Book) error {
	budget, err := budgetMonth(book, "")
	if err != nil {
		return err
	}
	_, err = readBudget(ctx, tx, bookID, budget)
	return err
}

func (s *Service) Budget(ctx context.Context, userID, month string) (Budget, error) {
	budget, err := budgetMonth(s.book(), month)
	if err != nil {
		return Budget{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (Budget, error) {
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return budget, nil
		}
		if err != nil {
			return Budget{}, err
		}
		result, err := readBudget(ctx, tx, bookID, budget)
		if err != nil {
			return result, err
		}
		result.ForeignDebtMinor, err = foreignDebtsOn(ctx, tx, bookID, budget.AsOfDate)
		return result, err
	})
}

func normalizeBudgetMovement(in BudgetMovementInput) (BudgetMovementInput, error) {
	if !validDay(in.Month+"-01") || in.AmountMinor < 1 || in.AmountMinor > maxMinor {
		return in, validation("请填写有效月份及正数预算移动金额")
	}
	for _, field := range []**string{&in.FromCategoryID, &in.ToCategoryID} {
		if *field != nil {
			id, err := canonicalID(**field)
			if err != nil {
				return in, err
			}
			*field = &id
		}
	}
	from, to := in.FromCategoryID, in.ToCategoryID
	switch in.Kind {
	case "allocate", "cover_overspending":
		if from == nil && to != nil {
			return in, nil
		}
	case "return":
		if from != nil && to == nil {
			return in, nil
		}
	case "move":
		if from != nil && to != nil && *from != *to {
			return in, nil
		}
	}
	return in, validation("预算移动的类型或分类无效")
}

func validateBudgetMovement(budget Budget, in BudgetMovementInput) error {
	budgetConflict := func(message string) error { return conflict("ledger_budget_conflict", message) }
	if in.FromCategoryID != nil {
		from, ok := budget.category(*in.FromCategoryID)
		if !ok || from.AvailableMinor < in.AmountMinor {
			return budgetConflict("来源分类的可用额不足")
		}
	}
	if in.ToCategoryID == nil {
		return nil
	}
	to, ok := budget.category(*in.ToCategoryID)
	if !ok || (to.Archived && (to.AvailableMinor >= 0 || in.AmountMinor > -to.AvailableMinor)) {
		return budgetConflict("目标分类已归档或超支金额已变化")
	}
	switch in.Kind {
	case "allocate":
		increase := max(0, to.AvailableMinor+in.AmountMinor) - max(0, to.AvailableMinor)
		if budget.UnassignedMinor < increase {
			return budgetConflict("待分配资金不足或存在资金缺口")
		}
	case "cover_overspending":
		if budget.UnassignedMinor < 0 || to.AvailableMinor != -in.AmountMinor {
			return budgetConflict("资金存在缺口或超支金额已变化")
		}
	}
	return nil
}

func (s *Service) CreateBudgetMovement(ctx context.Context, userID, rawOperationID string, in BudgetMovementInput) (BudgetMovement, error) {
	operationID, err := canonicalID(rawOperationID)
	if err != nil {
		return BudgetMovement{}, err
	}
	in, err = normalizeBudgetMovement(in)
	if err != nil {
		return BudgetMovement{}, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return BudgetMovement{}, ledgerError("生成预算请求摘要", err)
	}
	hash := sha256.Sum256(body)
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (BudgetMovement, error) {
		m, storedHash, err := findBudgetMovement(ctx, tx, bookID, operationID)
		if err == nil {
			if !bytes.Equal(storedHash, hash[:]) {
				return BudgetMovement{}, conflict("ledger_operation_conflict", "同一个提交标识已用于不同的预算移动")
			}
			return m, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return BudgetMovement{}, err
		}
		month, err := budgetMonth(s.book(), "")
		if err != nil {
			return BudgetMovement{}, err
		}
		if in.Month != month.Month {
			return BudgetMovement{}, conflict("ledger_budget_conflict", "只能调整当前月的预算")
		}
		for _, id := range []*string{in.FromCategoryID, in.ToCategoryID} {
			if id != nil {
				c, err := findCategory(ctx, tx, bookID, *id)
				if err != nil {
					return BudgetMovement{}, err
				}
				if c.Kind != "expense" {
					return BudgetMovement{}, validation("预算仅支持支出分类")
				}
			}
		}
		h, err := loadBudgetHistory(ctx, tx, bookID, month)
		if err != nil {
			return BudgetMovement{}, err
		}
		current, _, err := h.calculate(month, "")
		if err != nil {
			return BudgetMovement{}, err
		}
		if err := validateBudgetMovement(current, in); err != nil {
			return BudgetMovement{}, err
		}
		h.movements = append(h.movements, BudgetMovement{BudgetMovementInput: in})
		if _, _, err := h.calculate(month, ""); err != nil {
			return BudgetMovement{}, err
		}
		return insertBudgetMovement(ctx, tx, bookID, uuid.NewString(), operationID, hash[:], in)
	})
}

func (s *Service) BudgetActivity(ctx context.Context, userID, categoryID string, f TransactionFilter) (BudgetActivity, error) {
	budget, err := budgetMonth(s.book(), f.Month)
	if err != nil {
		return BudgetActivity{}, err
	}
	f = TransactionFilter{Month: budget.Month, CategoryID: categoryID, Limit: f.Limit, Cursor: f.Cursor}
	f, err = normalizeFilter(f, budget.Book)
	if err != nil {
		return BudgetActivity{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (BudgetActivity, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return BudgetActivity{}, err
		}
		category, err := findCategory(ctx, tx, bookID, f.CategoryID)
		if err != nil {
			return BudgetActivity{}, err
		}
		if category.Kind != "expense" {
			return BudgetActivity{}, ErrNotFound
		}
		scope := cursorScope("budget-activity:"+bookID, f)
		after, err := decodeCursor(f.Cursor, scope, f.Month)
		if err != nil {
			return BudgetActivity{}, err
		}
		budget.Book.Initialized = true
		h, err := loadBudgetHistory(ctx, tx, bookID, budget)
		if err != nil {
			return BudgetActivity{}, err
		}
		current, entries, err := h.calculate(budget, category.ID)
		if err != nil {
			return BudgetActivity{}, err
		}
		row, _ := current.category(category.ID)
		result := BudgetActivity{Book: current.Book, Month: current.Month, Category: category,
			NetUsedMinor: row.NetUsedMinor, Entries: make([]BudgetEntry, 0, f.Limit)}
		slices.SortFunc(entries, func(a, b budgetActivityEntry) int {
			t := a.transaction
			return -compareBudgetCursor(t, pageCursor{Date: b.Date, CreatedAt: b.transaction.CreatedAt, ID: b.TransactionID})
		})
		var last Transaction
		for _, entry := range entries {
			if after != nil && compareBudgetCursor(entry.transaction, *after) >= 0 {
				continue
			}
			if len(result.Entries) == f.Limit {
				cursor, err := encodeCursor(scope, last)
				result.NextCursor = &cursor
				return result, err
			}
			result.Entries = append(result.Entries, entry.BudgetEntry)
			last = entry.transaction
		}
		return result, nil
	})
}

func compareBudgetCursor(t Transaction, c pageCursor) int {
	if order := cmp.Compare(t.Date, c.Date); order != 0 {
		return order
	}
	if order := t.CreatedAt.Compare(c.CreatedAt); order != 0 {
		return order
	}
	return cmp.Compare(t.ID, c.ID)
}

func (s *Service) PreviewExpense(ctx context.Context, userID string, in TransactionInput) (ExpensePreview, error) {
	if in.Kind != "expense" {
		return ExpensePreview{}, validation("仅支持支出或信用账户还款预览")
	}
	book := s.book()
	in, err := normalizeTransaction(in, book.Today)
	if err != nil {
		return ExpensePreview{}, err
	}
	budget, err := budgetMonth(book, in.Date[:7])
	if err != nil {
		return ExpensePreview{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (ExpensePreview, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return ExpensePreview{}, err
		}
		candidate := Transaction{TransactionInput: in}
		if err := validateTransactionRefs(ctx, tx, bookID, &candidate, Transaction{}); err != nil {
			return ExpensePreview{}, err
		}
		if candidate.Currency != cny {
			return ExpensePreview{Kind: "expense", Month: budget.Month, Currency: candidate.Currency}, nil
		}
		h, err := loadBudgetHistory(ctx, tx, bookID, budget)
		if err != nil {
			return ExpensePreview{}, err
		}
		before, _, err := h.calculate(budget, "")
		if err != nil {
			return ExpensePreview{}, err
		}
		index := len(h.transactions)
		for index > 0 && h.transactions[index-1].Date > in.Date {
			index--
		}
		// An empty ID is reserved here for the candidate, after all existing transactions on that date.
		h.transactions = slices.Insert(h.transactions, index, candidate)
		after, entries, err := h.calculate(budget, in.CategoryID)
		if err != nil {
			return ExpensePreview{}, err
		}
		previous, _ := before.category(in.CategoryID)
		projected, _ := after.category(in.CategoryID)
		result := ExpensePreview{Kind: "expense", Month: budget.Month,
			AvailableBeforeMinor: previous.AvailableMinor, AvailableAfterMinor: projected.AvailableMinor}
		for _, entry := range entries {
			if entry.TransactionID == "" {
				result.BudgetUsedMinor = entry.BudgetUsedMinor
				break
			}
		}
		return result, nil
	})
}
