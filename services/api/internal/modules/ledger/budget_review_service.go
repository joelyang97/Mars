package ledger

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
)

func (h budgetHistory) replaySnapshots(book Book, targetMonths []string) (map[string]Budget, error) {
	if len(targetMonths) == 0 {
		return map[string]Budget{}, nil
	}
	lastMonth := targetMonths[len(targetMonths)-1]
	lastBudget, err := budgetMonth(book, lastMonth)
	if err != nil {
		return nil, err
	}
	months := h.groupByMonth(lastBudget)
	for _, m := range targetMonths {
		if months[m] == nil {
			months[m] = &budgetMonthEvents{}
		}
	}
	keys := make([]string, 0, len(months))
	for m := range months {
		if m <= lastMonth {
			keys = append(keys, m)
		}
	}
	slices.Sort(keys)

	targetSet := make(map[string]bool, len(targetMonths))
	for _, m := range targetMonths {
		targetSet[m] = true
	}

	state := budgetReplay{balances: make(map[string]budgetBalance, len(h.openings))}
	out := make(map[string]Budget, len(targetMonths))
	for _, m := range keys {
		if _, err := h.applyMonth(&state, months[m], ""); err != nil {
			return nil, err
		}
		if targetSet[m] {
			mb, err := budgetMonth(book, m)
			if err != nil {
				return nil, err
			}
			mb.Book.Initialized = true
			out[m] = h.closeMonth(mb, state)
		}
	}
	return out, nil
}

type BudgetReviewQuery struct {
	Scope    string
	Month    string
	Year     int
	Baseline string
}

func (s *Service) BudgetReview(ctx context.Context, userID string, q BudgetReviewQuery) (BudgetReview, error) {
	scope, month, year, baseline := q.Scope, q.Month, q.Year, q.Baseline
	if scope == "" {
		scope = "month"
	}
	if scope != "month" && scope != "year" {
		return BudgetReview{}, validation("复盘范围无效")
	}
	if baseline == "" {
		baseline = "plan"
	}
	if baseline != "plan" && baseline != "envelope" {
		return BudgetReview{}, validation("复盘基线无效")
	}
	book := s.book()

	if scope == "month" {
		budget, err := budgetMonth(book, month)
		if err != nil {
			return BudgetReview{}, err
		}
		return ledgerTx(ctx, s, true, func(tx pgx.Tx) (BudgetReview, error) {
			bookID, err := findBook(ctx, tx, userID)
			if errors.Is(err, ErrNotFound) {
				return buildMonthlyBudgetReview(budget, nil, baseline), nil
			}
			if err != nil {
				return BudgetReview{}, err
			}
			budget.Book.Initialized = true
			h, err := loadBudgetHistory(ctx, tx, bookID, budget)
			if err != nil {
				return BudgetReview{}, err
			}
			snap, _, err := h.calculate(budget, "")
			if err != nil {
				return BudgetReview{}, err
			}
			if err := attachBudgetPlans(ctx, tx, bookID, &snap); err != nil {
				return BudgetReview{}, err
			}
			var monthMoves []BudgetMovement
			for _, m := range h.movements {
				if m.Month == snap.Month {
					monthMoves = append(monthMoves, m)
				}
			}
			return buildMonthlyBudgetReview(snap, monthMoves, baseline), nil
		})
	}

	// scope == "year"
	if year == 0 {
		t, _ := parseBudgetMonthTime(book.CurrentMonth)
		year = t.Year()
	}
	if !validPlanYear(year, book.CurrentMonth) {
		return BudgetReview{}, validation("复盘年份无效或超出未来 5 年范围")
	}
	months := yearMonthStrings(year)

	var activeMonths []string
	for _, m := range months {
		if m <= book.CurrentMonth {
			activeMonths = append(activeMonths, m)
		}
	}

	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (BudgetReview, error) {
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return buildAnnualBudgetReview(annualReviewInput{Book: book, Year: year, Baseline: baseline}), nil
		}
		if err != nil {
			return BudgetReview{}, err
		}
		book.Initialized = true

		cats, err := categoriesForBook(ctx, tx, bookID, "expense", true)
		if err != nil {
			return BudgetReview{}, err
		}
		plansByMonth, err := budgetPlansForRange(ctx, tx, bookID, months[0], months[11])
		if err != nil {
			return BudgetReview{}, err
		}

		var snaps map[string]Budget
		var movements []BudgetMovement
		if len(activeMonths) > 0 {
			lastBudget, err := budgetMonth(book, activeMonths[len(activeMonths)-1])
			if err != nil {
				return BudgetReview{}, err
			}
			h, err := loadBudgetHistory(ctx, tx, bookID, lastBudget)
			if err != nil {
				return BudgetReview{}, err
			}
			snaps, err = h.replaySnapshots(book, activeMonths)
			if err != nil {
				return BudgetReview{}, err
			}
			movements = h.movements
		}

		return buildAnnualBudgetReview(annualReviewInput{
			Book:         book,
			Year:         year,
			Categories:   cats,
			SnapsByMonth: snaps,
			PlansByMonth: plansByMonth,
			Movements:    movements,
			Baseline:     baseline,
		}), nil
	})
}
