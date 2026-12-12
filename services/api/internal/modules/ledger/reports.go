package ledger

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type ReportMonth struct {
	Month string `json:"month"`
	Summary
}

type ReportExpenseCategory struct {
	CategoryID      string `json:"categoryId"`
	Name            string `json:"name"`
	NetExpenseMinor int64  `json:"netExpenseMinor"`
}

type Report struct {
	Book              Book                    `json:"book"`
	Month             string                  `json:"month"`
	Currency          string                  `json:"currency"`
	Summary           Summary                 `json:"summary"`
	Trend             []ReportMonth           `json:"trend"`
	ExpenseCategories []ReportExpenseCategory `json:"expenseCategories"`
}

func reportTrend(month time.Time) []ReportMonth {
	trend := make([]ReportMonth, 0, 6)
	for offset := -5; offset <= 0; offset++ {
		point := month.AddDate(0, offset, 0)
		if point.Year() >= 1 {
			trend = append(trend, ReportMonth{Month: point.Format("2006-01")})
		}
	}
	return trend
}

func (s *Service) Reports(ctx context.Context, userID, month, currency string) (Report, error) {
	book := s.book()
	filter, err := normalizeFilter(TransactionFilter{Month: month, Currency: currency}, book)
	if err != nil {
		return Report{}, err
	}
	selected, err := time.Parse("2006-01", filter.Month)
	if err != nil {
		return Report{}, validation("月份无效")
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (Report, error) {
		result := Report{Book: book, Month: filter.Month, Currency: filter.Currency, Trend: reportTrend(selected),
			ExpenseCategories: make([]ReportExpenseCategory, 0)}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return result, nil
		}
		if err != nil {
			return result, err
		}
		result.Book.Initialized = true
		months, err := reportMonthSums(ctx, tx, bookID, result.Trend[0].Month, result.Month, result.Currency)
		if err != nil {
			return result, err
		}
		for i, point := range result.Trend {
			result.Trend[i].Summary = months[point.Month].summary()
		}
		result.Summary = result.Trend[len(result.Trend)-1].Summary

		categories, err := reportCategorySums(ctx, tx, bookID, result.Month, result.Currency)
		if err != nil {
			return result, err
		}
		for _, c := range categories {
			result.ExpenseCategories = append(result.ExpenseCategories, ReportExpenseCategory{
				CategoryID: c.id, Name: c.name, NetExpenseMinor: c.sums.summary().NetExpenseMinor,
			})
		}
		slices.SortFunc(result.ExpenseCategories, func(a, b ReportExpenseCategory) int {
			if order := cmp.Compare(b.NetExpenseMinor, a.NetExpenseMinor); order != 0 {
				return order
			}
			return cmp.Compare(a.CategoryID, b.CategoryID)
		})
		return result, nil
	})
}
