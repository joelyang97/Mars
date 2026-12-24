package ledger

import (
	"math"
	"slices"
	"time"
)

type BudgetCategory struct {
	CategoryID       string `json:"categoryId"`
	Name             string `json:"name"`
	Archived         bool   `json:"archived"`
	CarryoverMinor   int64  `json:"carryoverMinor"`
	NetAssignedMinor int64  `json:"netAssignedMinor"`
	NetUsedMinor     int64  `json:"netUsedMinor"`
	AvailableMinor   int64  `json:"availableMinor"`
}

type Budget struct {
	Book             Book             `json:"book"`
	Month            string           `json:"month"`
	AsOfDate         string           `json:"asOfDate"`
	CanEdit          bool             `json:"canEdit"`
	BudgetFundsMinor int64            `json:"budgetFundsMinor"`
	UnassignedMinor  int64            `json:"unassignedMinor"`
	Categories       []BudgetCategory `json:"categories"`
	ForeignDebtMinor map[string]int64 `json:"foreignDebtMinor,omitempty"`
}

type BudgetMovementInput struct {
	Month          string  `json:"month"`
	Kind           string  `json:"kind"`
	AmountMinor    int64   `json:"amountMinor"`
	FromCategoryID *string `json:"fromCategoryId"`
	ToCategoryID   *string `json:"toCategoryId"`
}

type BudgetMovement struct {
	ID string `json:"id"`
	BudgetMovementInput
	CreatedAt time.Time `json:"createdAt"`
}

type BudgetEntry struct {
	TransactionID   string `json:"transactionId"`
	Date            string `json:"date"`
	Kind            string `json:"kind"`
	AmountMinor     int64  `json:"amountMinor"`
	BudgetUsedMinor int64  `json:"budgetUsedMinor"`
}

type BudgetActivity struct {
	Book         Book          `json:"book"`
	Month        string        `json:"month"`
	Category     Category      `json:"category"`
	NetUsedMinor int64         `json:"netUsedMinor"`
	Entries      []BudgetEntry `json:"entries"`
	NextCursor   *string       `json:"nextCursor"`
}

type ExpensePreview struct {
	Kind                 string `json:"kind"`
	Month                string `json:"month"`
	Currency             string `json:"currency,omitempty"`
	AvailableBeforeMinor int64  `json:"availableBeforeMinor"`
	AvailableAfterMinor  int64  `json:"availableAfterMinor"`
	BudgetUsedMinor      int64  `json:"budgetUsedMinor"`
}

func budgetMonth(book Book, month string) (Budget, error) {
	f, err := normalizeFilter(TransactionFilter{Month: month}, book)
	if err != nil {
		return Budget{}, err
	}
	result := Budget{Book: book, Month: f.Month, AsOfDate: book.Today,
		CanEdit: f.Month == book.CurrentMonth, Categories: make([]BudgetCategory, 0)}
	if !result.CanEdit {
		start, err := time.Parse("2006-01", f.Month)
		if err != nil {
			return Budget{}, err
		}
		result.AsOfDate = start.AddDate(0, 1, -1).Format(time.DateOnly)
	}
	return result, nil
}

type budgetLinkOverride struct {
	categoryID string
	applyUsage bool
}

type budgetHistory struct {
	openings      []budgetOpening
	categories    []Category
	transactions  []Transaction
	movements     []BudgetMovement
	linkOverrides map[string]budgetLinkOverride
}

type budgetOpening struct {
	accountID string
	date      string
	credit    bool
	balance   int64
}

type budgetActivityEntry struct {
	transaction Transaction
	BudgetEntry
}

type budgetMonthEvents struct {
	openings     []budgetOpening
	transactions []Transaction
	movements    []BudgetMovement
}

func budgetValue(credit bool, balance int64) int64 {
	if credit {
		return min(balance, 0)
	}
	return balance
}

func addBudgetAmount(total *int64, delta int64) error {
	if delta > 0 && *total > math.MaxInt64-delta || delta < 0 && *total < math.MinInt64-delta {
		return amountOutOfRange()
	}
	*total += delta
	return nil
}

func budgetAmountInRange(amount int64) bool { return amount >= -maxMinor && amount <= maxMinor }

type budgetBalance struct {
	credit bool
	amount int64
}

func applyBudgetTransaction(t Transaction, balances map[string]budgetBalance, funds *int64) (int64, error) {
	apply := func(id string, delta int64) (int64, error) {
		a := balances[id]
		before := budgetValue(a.credit, a.amount)
		if err := addBudgetAmount(&a.amount, delta); err != nil {
			return 0, err
		}
		balances[id] = a
		after := budgetValue(a.credit, a.amount)
		return before - after, addBudgetAmount(funds, after-before)
	}
	switch t.Kind {
	case "expense":
		return apply(t.AccountID, -t.AmountMinor)
	case "income", "refund":
		return apply(t.AccountID, t.AmountMinor)
	case "transfer":
		if t.DebitAmountMinor > 0 {
			_, err := apply(t.FromAccountID, -t.DebitAmountMinor)
			return 0, err
		}
		if _, err := apply(t.FromAccountID, -t.AmountMinor); err != nil {
			return 0, err
		}
		_, err := apply(t.ToAccountID, t.AmountMinor)
		return 0, err
	}
	return 0, validation("交易类型无效")
}

// A backdated edit can put the original expense after a same-day refund in creation order.
func orderBudgetTransactions(transactions []Transaction) []Transaction {
	ordered := make([]Transaction, 0, len(transactions))
	seen := make(map[string]bool)
	pending := make(map[string][]Transaction)
	for _, t := range transactions {
		if t.Kind == "refund" && !seen[t.OriginalExpenseID] {
			pending[t.OriginalExpenseID] = append(pending[t.OriginalExpenseID], t)
			continue
		}
		ordered = append(ordered, t)
		if t.Kind == "expense" {
			seen[t.ID] = true
			ordered = append(ordered, pending[t.ID]...)
			delete(pending, t.ID)
		}
	}
	return ordered
}

// Replay just the months with events and the requested month. Empty months only carry positive balances forward.
func (h budgetHistory) calculate(result Budget, activityCategoryID string) (Budget, []budgetActivityEntry, error) {
	months := map[string]*budgetMonthEvents{result.Month: {}}
	events := func(month string) *budgetMonthEvents {
		if months[month] == nil {
			months[month] = &budgetMonthEvents{}
		}
		return months[month]
	}
	for _, a := range h.openings {
		if a.date <= result.AsOfDate {
			month := events(a.date[:7])
			month.openings = append(month.openings, a)
		}
	}
	for _, t := range orderBudgetTransactions(h.transactions) {
		month := events(t.Date[:7])
		month.transactions = append(month.transactions, t)
	}
	for _, m := range h.movements {
		month := events(m.Month)
		month.movements = append(month.movements, m)
	}
	keys := make([]string, 0, len(months))
	for month := range months {
		keys = append(keys, month)
	}
	slices.Sort(keys)
	balances := make(map[string]budgetBalance, len(h.openings))
	rows := make(map[string]BudgetCategory)
	var entries []budgetActivityEntry
	var funds int64
	for _, month := range keys {
		next := make(map[string]BudgetCategory)
		for id, row := range rows {
			if row.AvailableMinor > 0 {
				next[id] = BudgetCategory{CarryoverMinor: row.AvailableMinor}
			}
		}
		rows = next
		for _, a := range months[month].openings {
			balances[a.accountID] = budgetBalance{credit: a.credit, amount: a.balance}
			if err := addBudgetAmount(&funds, budgetValue(a.credit, a.balance)); err != nil {
				return Budget{}, nil, err
			}
		}
		for _, t := range months[month].transactions {
			used, err := applyBudgetTransaction(t, balances, &funds)
			if err != nil {
				return Budget{}, nil, err
			}
			applyUsage := t.Kind == "expense" || t.Kind == "refund"
			catID := t.CategoryID
			if ov, linked := h.linkOverrides[t.ID]; linked {
				applyUsage = ov.applyUsage
				if ov.categoryID != "" {
					catID = ov.categoryID
				}
			}
			if used != 0 && applyUsage && catID != "" {
				row := rows[catID]
				if err := addBudgetAmount(&row.NetUsedMinor, used); err != nil {
					return Budget{}, nil, err
				}
				rows[catID] = row
				if month == result.Month && catID == activityCategoryID {
					entries = append(entries, budgetActivityEntry{t, BudgetEntry{t.ID, t.Date, t.Kind, t.AmountMinor, used}})
				}
			}
		}
		for _, m := range months[month].movements {
			if err := applyBudgetMovement(rows, m.BudgetMovementInput); err != nil {
				return Budget{}, nil, err
			}
		}
		var assigned int64
		for id, row := range rows {
			if !budgetAmountInRange(row.NetAssignedMinor) || !budgetAmountInRange(row.NetUsedMinor) {
				return Budget{}, nil, amountOutOfRange()
			}
			row.AvailableMinor = row.CarryoverMinor + row.NetAssignedMinor - row.NetUsedMinor
			if !budgetAmountInRange(row.AvailableMinor) {
				return Budget{}, nil, amountOutOfRange()
			}
			rows[id] = row
			assigned += max(0, row.AvailableMinor)
			if assigned > maxMinor*2 {
				return Budget{}, nil, amountOutOfRange()
			}
		}
		if !budgetAmountInRange(funds) || !budgetAmountInRange(funds-assigned) {
			return Budget{}, nil, amountOutOfRange()
		}
		result.BudgetFundsMinor, result.UnassignedMinor = funds, funds-assigned
	}
	for _, c := range h.categories {
		row, hasActivity := rows[c.ID]
		if !c.Archived || hasActivity {
			row.CategoryID, row.Name, row.Archived = c.ID, c.Name, c.Archived
			result.Categories = append(result.Categories, row)
		}
	}
	return result, entries, nil
}

func applyBudgetMovement(rows map[string]BudgetCategory, in BudgetMovementInput) error {
	for _, change := range []struct {
		id    *string
		delta int64
	}{{in.FromCategoryID, -in.AmountMinor}, {in.ToCategoryID, in.AmountMinor}} {
		if change.id != nil {
			row := rows[*change.id]
			if err := addBudgetAmount(&row.NetAssignedMinor, change.delta); err != nil {
				return err
			}
			rows[*change.id] = row
		}
	}
	return nil
}

func (b Budget) category(id string) (BudgetCategory, bool) {
	for _, c := range b.Categories {
		if c.CategoryID == id {
			return c, true
		}
	}
	return BudgetCategory{}, false
}
