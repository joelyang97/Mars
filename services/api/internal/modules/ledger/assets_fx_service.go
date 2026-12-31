package ledger

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// --- FX Rates Service ---

func (s *Service) FXRates(ctx context.Context, userID, rawDate string) (FXRateList, error) {
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return FXRateList{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (FXRateList, error) {
		result := FXRateList{Book: book, AsOfDate: asOf, Summaries: make([]FXRateSummary, 0), History: make([]FXRate, 0)}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			resolved := resolveFXForDate(nil, asOf)
			for _, ccy := range assetFXCurrencies {
				result.Summaries = append(result.Summaries, resolved[ccy])
			}
			return result, nil
		}
		if err != nil {
			return result, err
		}
		result.Book.Initialized = true
		rates, err := listFXRates(ctx, tx, bookID)
		if err != nil {
			return result, err
		}
		resolved := resolveFXForDate(rates, asOf)
		for _, ccy := range assetFXCurrencies {
			result.Summaries = append(result.Summaries, resolved[ccy])
		}
		result.History = rates
		return result, nil
	})
}

func (s *Service) RefreshFXRates(ctx context.Context, userID string) (FXRefreshResult, error) {
	batch, err := s.fetchDualSourceFX(ctx)
	if err != nil {
		return FXRefreshResult{}, conflict("ledger_fx_fetch_failed", err.Error())
	}
	if len(batch.Items) == 0 && len(batch.Rejected) > 0 {
		return FXRefreshResult{}, conflict("ledger_fx_cross_check_failed", strings.Join(batch.Warnings, "；"))
	}
	book := s.book()
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (FXRefreshResult, error) {
		updated := 0
		for _, ccy := range assetFXCurrencies {
			item, ok := batch.Items[ccy]
			if !ok {
				continue
			}
			if err := upsertAutoFXRate(ctx, tx, bookID, uuid.NewString(), ccy, batch.Date, item.Rate, item.Source); err != nil {
				return FXRefreshResult{}, err
			}
			updated++
		}
		rates, err := listFXRates(ctx, tx, bookID)
		if err != nil {
			return FXRefreshResult{}, err
		}
		resolved := resolveFXForDate(rates, book.Today)
		summaries := make([]FXRateSummary, 0, len(assetFXCurrencies))
		for _, ccy := range assetFXCurrencies {
			summaries = append(summaries, resolved[ccy])
		}
		return FXRefreshResult{
			UpdatedCount: updated,
			RateDate:     batch.Date,
			Source:       batch.SourceText,
			Summaries:    summaries,
			Rejected:     batch.Rejected,
			Warnings:     batch.Warnings,
		}, nil
	})
}

func (s *Service) SetFXRateOverride(ctx context.Context, userID string, in FXRateOverrideInput) (FXRateList, error) {
	book := s.book()
	ccy, err := normalizeFXCurrency(in.Currency)
	if err != nil {
		return FXRateList{}, err
	}
	if !validDay(in.RateDate) || in.RateDate > book.Today {
		return FXRateList{}, validation("汇率日期无效或晚于今天")
	}
	rate := strings.TrimSpace(in.Rate)
	if rate != "" {
		rate, err = normalizeRate(rate)
		if err != nil {
			return FXRateList{}, err
		}
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (FXRateList, error) {
		if err := upsertManualFXRate(ctx, tx, bookID, uuid.NewString(), ccy, in.RateDate, rate); err != nil {
			return FXRateList{}, err
		}
		rates, err := listFXRates(ctx, tx, bookID)
		if err != nil {
			return FXRateList{}, err
		}
		resolved := resolveFXForDate(rates, book.Today)
		summaries := make([]FXRateSummary, 0, len(assetFXCurrencies))
		for _, c := range assetFXCurrencies {
			summaries = append(summaries, resolved[c])
		}
		book.Initialized = true
		return FXRateList{Book: book, AsOfDate: book.Today, Summaries: summaries, History: rates}, nil
	})
}

// RefreshAllBooksFXRates fetches daily dual-source (CFETS + ECB) rates once and upserts auto_rate
// for all books without overwriting any user manual overrides.
func (s *Service) RefreshAllBooksFXRates(ctx context.Context) (int, error) {
	batch, err := s.fetchDualSourceFX(ctx)
	if err != nil {
		return 0, err
	}
	if len(batch.Items) == 0 && len(batch.Rejected) > 0 {
		return 0, errors.New(strings.Join(batch.Warnings, "；"))
	}
	bookIDs, err := ledgerTx(ctx, s, true, func(tx pgx.Tx) ([]string, error) {
		return listAllBookIDs(ctx, tx)
	})
	if err != nil {
		return 0, err
	}
	var updated int
	var failed error
	if len(batch.Rejected) > 0 {
		failed = errors.New(strings.Join(batch.Warnings, "；"))
	}
	for _, bookID := range bookIDs {
		if ctx.Err() != nil {
			return updated, errors.Join(failed, ctx.Err())
		}
		_, err := ledgerTx(ctx, s, false, func(tx pgx.Tx) (struct{}, error) {
			for _, currency := range assetFXCurrencies {
				item, ok := batch.Items[currency]
				if !ok {
					continue
				}
				if err := upsertAutoFXRate(ctx, tx, bookID, uuid.NewString(), currency, batch.Date, item.Rate, item.Source); err != nil {
					return struct{}{}, err
				}
			}
			return struct{}{}, nil
		})
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		updated++
	}
	return updated, failed
}

// RunFXPoller periodically fetches dual-source (CFETS + ECB) reference FX rates in the background.
func RunFXPoller(ctx context.Context, svc *Service, log *slog.Logger, interval time.Duration) {
	if interval <= 0 {
		interval = 12 * time.Hour
	}
	syncOnce := func() {
		fetchCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		books, err := svc.RefreshAllBooksFXRates(fetchCtx)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				log.Warn("ledger daily fx sync failed", "err", err)
			}
			return
		}
		if books > 0 {
			log.Info("ledger daily fx synced", "books", books)
		}
	}
	// Run once on startup (non-blocking for server boot) and then every interval.
	syncOnce()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			syncOnce()
		}
	}
}
