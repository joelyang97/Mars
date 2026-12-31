package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Service) normalizeAsOfDate(raw string, book Book) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return book.Today, nil
	}
	if !validDay(raw) || raw > book.Today {
		return "", validation("报表日期无效或晚于今天")
	}
	return raw, nil
}

// --- Public Overview, Trend, Net Worth Change, Financial Health ---

func (s *Service) AssetOverview(ctx context.Context, userID, rawDate string) (AssetOverview, error) {
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return AssetOverview{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (AssetOverview, error) {
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return AssetOverview{Book: book, AsOfDate: asOf, Items: []AssetItem{}, Conversions: []CurrencyConversionRow{}, Todos: []AssetTodo{}}, nil
		}
		if err != nil {
			return AssetOverview{}, err
		}
		book.Initialized = true
		// Compute month-to-date delta (compare end of previous month to asOf)
		t, _ := time.Parse(time.DateOnly, asOf)
		prevMonthEnd := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1).Format(time.DateOnly)
		data, err := loadBookAssetData(ctx, tx, bookID, asOf, prevMonthEnd)
		if err != nil {
			return AssetOverview{}, err
		}
		ov := computeOverviewOn(book, asOf, data, true)
		ov.MonthStartDate = prevMonthEnd
		if !ov.PartialTotal {
			prevOv := computeOverviewOn(book, prevMonthEnd, data, false)
			if !prevOv.PartialTotal {
				delta := ov.TotalNetWorthMinor - prevOv.TotalNetWorthMinor
				ov.MonthDeltaMinor = &delta
			}
		}
		return ov, nil
	})
}

func (s *Service) AssetTrend(ctx context.Context, userID, granularity, rawDate string) (AssetTrend, error) {
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return AssetTrend{}, err
	}
	switch granularity {
	case "", "month":
		granularity = "month"
	case "day", "year":
	default:
		return AssetTrend{}, validation("趋势粒度须为 day、month 或 year")
	}

	dates := buildTrendDates(asOf, granularity)
	snapshotDates := make([]string, len(dates))
	for i, d := range dates {
		snapshotDates[i] = d.date
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (AssetTrend, error) {
		res := AssetTrend{Book: book, Granularity: granularity, AsOfDate: asOf, Points: make([]AssetTrendPoint, 0, len(dates))}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		res.Book.Initialized = true
		data, err := loadBookAssetData(ctx, tx, bookID, snapshotDates...)
		if err != nil {
			return res, err
		}
		for _, d := range dates {
			ov := computeOverviewOn(res.Book, d.date, data, false)
			pt := AssetTrendPoint{
				Date:                  d.date,
				Label:                 d.label,
				CNYNetWorthMinor:      ov.CNYNetWorthMinor,
				TotalAssetsMinor:      ov.TotalAssetsMinor,
				TotalLiabilitiesMinor: ov.TotalLiabilitiesMinor,
				HasExpiredFX:          ov.UnconvertedCount > 0,
				HasStaleQuote:         ov.MissingValuationCount > 0,
			}
			for _, conv := range ov.Conversions {
				if conv.StaleDays > 0 && !conv.Expired {
					pt.HasStaleFX = true
				}
			}
			if ov.UnconvertedCount == 0 && ov.MissingValuationCount == 0 {
				v := ov.TotalNetWorthMinor
				pt.TotalNetWorthMinor = &v
			}
			res.Points = append(res.Points, pt)
		}
		return res, nil
	})
}

type trendDateSpec struct {
	date  string
	label string
}

func buildTrendDates(asOfDate, granularity string) []trendDateSpec {
	t, _ := time.Parse(time.DateOnly, asOfDate)
	var out []trendDateSpec
	switch granularity {
	case "day":
		for i := 13; i >= 0; i-- {
			d := t.AddDate(0, 0, -i)
			out = append(out, trendDateSpec{date: d.Format(time.DateOnly), label: d.Format("01-02")})
		}
	case "year":
		for i := 4; i >= 0; i-- {
			y := t.Year() - i
			d := time.Date(y, 12, 31, 0, 0, 0, 0, time.UTC)
			if y == t.Year() {
				d = t
			}
			out = append(out, trendDateSpec{date: d.Format(time.DateOnly), label: fmt.Sprintf("%d年", y)})
		}
	default: // month: last 6 months
		for i := 5; i >= 0; i-- {
			firstOfMonth := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -i, 0)
			monthEnd := firstOfMonth.AddDate(0, 1, -1)
			if i == 0 || monthEnd.After(t) {
				monthEnd = t
			}
			out = append(out, trendDateSpec{date: monthEnd.Format(time.DateOnly), label: firstOfMonth.Format("2006-01")})
		}
	}
	return out
}

func (s *Service) NetWorthChange(ctx context.Context, userID, rawStart, rawEnd string) (NetWorthChange, error) {
	book := s.book()
	endDate, err := s.normalizeAsOfDate(rawEnd, book)
	if err != nil {
		return NetWorthChange{}, err
	}
	startDate := strings.TrimSpace(rawStart)
	if startDate == "" {
		t, _ := time.Parse(time.DateOnly, endDate)
		startDate = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if !validDay(startDate) || startDate >= endDate {
		return NetWorthChange{}, validation("起始日期须早于结束日期")
	}

	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (NetWorthChange, error) {
		res := NetWorthChange{
			Book:           book,
			StartDate:      startDate,
			EndDate:        endDate,
			Complete:       true,
			MissingReasons: []string{},
			Items:          []NetWorthChangeItem{},
		}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		res.Book.Initialized = true
		data, err := loadBookAssetData(ctx, tx, bookID, startDate, endDate)
		if err != nil {
			return res, err
		}
		inc, exp, err := periodCashflowSummary(ctx, tx, bookID, startDate, endDate, true)
		if err != nil {
			return res, err
		}
		return computeNetWorthChange(res.Book, startDate, endDate, data, periodCashflow{
			IncomeMinor:  inc,
			ExpenseMinor: exp,
		}), nil
	})
}

// --- P2 Financial Health (9 metrics) ---

func (s *Service) FinancialHealth(ctx context.Context, userID, rawDate string) (FinancialHealth, error) {
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return FinancialHealth{}, err
	}
	window := buildFinancialHealthWindow(asOf)

	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (FinancialHealth, error) {
		res := FinancialHealth{
			Book:           book,
			AsOfDate:       asOf,
			WindowStart:    window.Start,
			WindowEnd:      window.End,
			Metrics:        make([]HealthMetric, 0, 9),
			AssetBreakdown: make([]AssetClassShare, 0),
			Warnings:       make([]string, 0),
		}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		res.Book.Initialized = true
		data, err := loadBookAssetData(ctx, tx, bookID, asOf, window.StartPrev)
		if err != nil {
			return res, err
		}
		inc3m, dailyExp3m, err := periodCashflowSummary(ctx, tx, bookID, window.StartPrev, window.End, false)
		if err != nil {
			return res, err
		}
		return computeFinancialHealth(res.Book, asOf, window, data, periodCashflow{
			IncomeMinor:  inc3m,
			ExpenseMinor: dailyExp3m,
		}), nil
	})
}
