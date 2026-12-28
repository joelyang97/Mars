package ledger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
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
	batch, err := fetchDualSourceFXRates(ctx)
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

// --- Core Snapshot Computation Engine ---

type investmentHistory struct {
	valuations map[string][]InvestmentValuation
	transfers  map[string][]InvestmentTransfer
	holdings   map[string][]InvestmentHolding
	trades     map[string][]InvestmentTrade
	quotes     map[string][]investmentQuoteRow
}

func indexInvestmentHistory(valuations []InvestmentValuation, transfers []InvestmentTransfer, holdings []InvestmentHolding,
	trades []InvestmentTrade, quotes []investmentQuoteRow) investmentHistory {
	history := investmentHistory{
		valuations: groupInvestmentRows(valuations, func(row InvestmentValuation) string { return row.AccountID }),
		transfers:  groupInvestmentRows(transfers, func(row InvestmentTransfer) string { return row.InvestmentAccountID }),
		holdings:   groupInvestmentRows(holdings, func(row InvestmentHolding) string { return row.AccountID }),
		trades:     groupInvestmentRows(trades, func(row InvestmentTrade) string { return row.HoldingID }),
		quotes:     groupInvestmentRows(quotes, func(row investmentQuoteRow) string { return row.HoldingID }),
	}
	for _, holdingTrades := range history.trades {
		sortHoldingTrades(holdingTrades)
	}
	return history
}

func groupInvestmentRows[T any](rows []T, key func(T) string) map[string][]T {
	grouped := make(map[string][]T)
	for _, row := range rows {
		id := key(row)
		grouped[id] = append(grouped[id], row)
	}
	return grouped
}

func evaluateInvestmentAccountOn(acc InvestmentAccount, asOfDate string, history investmentHistory) (InvestmentAccount, []InvestmentHolding) {
	valuations, transfers, holdings := history.valuations[acc.ID], history.transfers[acc.ID], history.holdings[acc.ID]
	out := acc
	if acc.OpeningDate > asOfDate {
		return out, nil
	}

	if acc.Mode == "simple" {
		// Find latest valuation <= asOfDate
		var latest *InvestmentValuation
		for i := range valuations {
			v := valuations[i]
			if v.AccountID == acc.ID && v.ValuationDate <= asOfDate {
				if latest == nil || v.ValuationDate > latest.ValuationDate {
					cp := v
					latest = &cp
				}
			}
		}
		if latest == nil {
			out.TotalValueMinor = nil
			return out, nil
		}
		included := make(map[string]bool, len(latest.IncludedTransferIDs))
		for _, id := range latest.IncludedTransferIDs {
			included[id] = true
		}
		val := latest.ValueMinor
		for _, tr := range transfers {
			if tr.InvestmentAccountID != acc.ID || tr.Date > asOfDate {
				continue
			}
			if tr.Date < latest.ValuationDate {
				continue
			}
			if tr.Date == latest.ValuationDate && included[tr.ID] {
				continue
			}
			if tr.Direction == "in" {
				val += tr.AmountMinor
			} else {
				val -= tr.AmountMinor
			}
		}
		if val < 0 {
			val = 0
		}
		out.TotalValueMinor = &val
		out.HoldingsValueMinor = val
		out.ValuationDate = latest.ValuationDate
		return out, nil
	}

	// Detailed mode
	cash := acc.OpeningCashMinor
	for _, tr := range transfers {
		if tr.InvestmentAccountID == acc.ID && tr.Date <= asOfDate {
			if tr.Direction == "in" {
				cash += tr.AmountMinor
			} else {
				cash -= tr.AmountMinor
			}
		}
	}

	evaluatedHoldings := make([]InvestmentHolding, 0)
	var holdingsValue int64
	var realizedTotal int64
	var unrealizedTotal int64
	missingQuotes := 0
	staleQuotes := 0

	for _, h := range holdings {
		if h.AccountID != acc.ID {
			continue
		}
		trades := history.trades[h.ID]
		end := sort.Search(len(trades), func(i int) bool { return trades[i].Date > asOfDate })
		pos, err := replaySortedHoldingTrades(trades[:end], h.Currency)
		if err != nil {
			continue
		}
		cash += pos.CashDeltaMinor
		realizedTotal += pos.RealizedPnLMinor

		eh := h
		eh.Quantity = formatDecimalRat(pos.Quantity, 6)
		eh.AvgCost = formatDecimalRat(pos.AvgCost, 4)
		eh.CostBasisMinor = pos.CostBasisMinor
		eh.RealizedPnLMinor = pos.RealizedPnLMinor
		eh.DividendTotalMinor = pos.DividendTotalMinor

		// Find latest quote <= asOfDate
		var bestQuote *investmentQuoteRow
		bestPrice := ""
		bestSource := "none"
		for _, q := range history.quotes[h.ID] {
			if q.HoldingID != h.ID || q.QuoteDate > asOfDate {
				continue
			}
			price := q.ManualPrice
			src := "manual"
			if price == "" {
				price = q.AutoPrice
				src = q.AutoSource
				if src == "" && price != "" {
					src = "auto"
				}
			}
			if price == "" {
				continue
			}
			if bestQuote == nil || q.QuoteDate > bestQuote.QuoteDate {
				cp := q
				bestQuote = &cp
				bestPrice = price
				bestSource = src
			}
		}

		if pos.Quantity.Sign() == 0 {
			zero := int64(0)
			eh.MarketValueMinor = &zero
			eh.UnrealizedPnLMinor = &zero
			eh.QuoteStatus = "fresh"
		} else if bestQuote == nil {
			eh.QuoteStatus = "missing"
			eh.QuoteSource = "none"
			missingQuotes++
		} else {
			eh.LatestPrice = bestPrice
			eh.QuoteDate = bestQuote.QuoteDate
			eh.QuoteSource = bestSource
			diff := daysBetween(bestQuote.QuoteDate, asOfDate)
			eh.QuoteStaleDays = diff
			if diff == 0 {
				eh.QuoteStatus = "fresh"
			} else if diff <= 2 && h.AssetClass == "mutual_fund" {
				eh.QuoteStatus = "pending"
				staleQuotes++
			} else {
				eh.QuoteStatus = "stale"
				staleQuotes++
			}
			if mv, ok := ComputeHoldingMarketValue(h.Currency, pos.Quantity, bestPrice); ok {
				eh.MarketValueMinor = &mv
				unr := mv - pos.CostBasisMinor
				eh.UnrealizedPnLMinor = &unr
				holdingsValue += mv
				unrealizedTotal += unr
			} else {
				eh.QuoteStatus = "missing"
				missingQuotes++
			}
		}
		evaluatedHoldings = append(evaluatedHoldings, eh)
	}

	out.CashMinor = cash
	out.HoldingsValueMinor = holdingsValue
	out.RealizedPnLMinor = realizedTotal
	out.UnrealizedPnLMinor = unrealizedTotal
	out.MissingQuoteCount = missingQuotes
	out.StaleQuoteCount = staleQuotes
	out.ValuationDate = asOfDate
	if missingQuotes == 0 {
		total := cash + holdingsValue
		out.TotalValueMinor = &total
	} else {
		out.TotalValueMinor = nil
	}
	return out, evaluatedHoldings
}

func computeOverviewOn(
	book Book,
	asOfDate string,
	data bookAssetData,
	includeTodos bool,
) AssetOverview {
	res := AssetOverview{
		Book:        book,
		AsOfDate:    asOfDate,
		Items:       make([]AssetItem, 0),
		Conversions: make([]CurrencyConversionRow, 0),
		Todos:       make([]AssetTodo, 0),
	}

	earliest := data.earliestOpeningDate
	if earliest == "" && len(data.loans) == 0 && len(data.receivables) == 0 && len(data.invAccounts) == 0 && len(data.physicalAssets) == 0 {
		return res
	}
	res.HasAnyAccounts = true
	res.EarliestOpeningDate = earliest
	if earliest != "" && asOfDate < earliest && len(data.loans) == 0 && len(data.receivables) == 0 && len(data.invAccounts) == 0 && len(data.physicalAssets) == 0 {
		res.BeforeEarliestOpening = true
	}

	fxMap := resolveFXForDate(data.fxRates, asOfDate)
	convertItem := func(item *AssetItem) {
		if item.MissingValue {
			res.MissingValuationCount++
			res.PartialTotal = true
			return
		}
		if item.Currency == cny {
			v := item.OriginalMinor
			item.CNYMinor = &v
			return
		}
		fx := fxMap[item.Currency]
		if fx.Missing {
			item.Unconverted = true
			item.StatusReason = "缺少汇率"
			res.UnconvertedCount++
			res.PartialTotal = true
			return
		}
		if fx.Expired {
			item.Unconverted = true
			item.FXRate = fx.EffectiveRate
			item.FXRateDate = fx.RateDate
			item.FXSource = fx.Source
			item.StatusReason = fmt.Sprintf("汇率已过期（%s）", fx.RateDate)
			res.UnconvertedCount++
			res.PartialTotal = true
			return
		}
		converted, err := convertToCNYMinor(item.Currency, item.OriginalMinor, fx.EffectiveRate)
		if err != nil {
			item.Unconverted = true
			item.StatusReason = "汇率折算超范围"
			res.UnconvertedCount++
			res.PartialTotal = true
			return
		}
		item.CNYMinor = &converted
		item.FXRate = fx.EffectiveRate
		item.FXRateDate = fx.RateDate
		item.FXSource = fx.Source
		if fx.StaleDays > 0 {
			item.Stale = true
			item.StatusReason = fmt.Sprintf("沿用 %s 汇率", fx.RateDate)
			res.StaleCount++
		}
	}

	// 1. Cash/Bank/Wallet/Credit accounts
	for _, snap := range data.accountSnapshots[asOfDate] {
		if snap.BalanceMinor == 0 && snap.Account.Archived {
			continue
		}
		item := ClassifyAccountForBalanceSheet(snap, asOfDate)
		convertItem(&item)
		res.Items = append(res.Items, item)
		if includeTodos && item.SubLabel == "普通账户负余额" {
			amt := item.OriginalMinor
			res.Todos = append(res.Todos, AssetTodo{
				ID:          "neg-" + item.ID,
				Priority:    "review",
				Kind:        "negative_balance",
				Title:       fmt.Sprintf("%s 出现负余额", item.Name),
				Detail:      "普通账户余额为负，建议核对是否漏记转入或透支",
				Date:        asOfDate,
				AmountMinor: &amt,
				Currency:    item.Currency,
				TargetPath:  "/ledger?accountId=" + item.AccountID,
			})
		}
	}

	// 2. Loans (liability)
	for _, loan := range data.loans {
		if loan.StartDate > asOfDate {
			continue
		}
		var reps []LoanRepayment
		needsRev := 0
		for _, r := range data.loanRepayments {
			if r.LoanID == loan.ID {
				reps = append(reps, r)
				if r.NeedsReview {
					needsRev++
				}
			}
		}
		rem := ComputeLoanRemaining(loan, reps, asOfDate)
		if rem <= 0 {
			continue
		}
		item := AssetItem{
			ID:            loan.ID,
			SourceType:    "loan",
			Name:          loan.Name,
			Category:      "loan",
			SubLabel:      "贷款剩余本金",
			Institution:   loan.Institution,
			Side:          "liability",
			Currency:      loan.Currency,
			OriginalMinor: rem,
			ValuationDate: asOfDate,
		}
		convertItem(&item)
		res.Items = append(res.Items, item)

		if includeTodos {
			if needsRev > 0 {
				res.Todos = append(res.Todos, AssetTodo{
					ID:         "loan-rev-" + loan.ID,
					Priority:   "review",
					Kind:       "tx_review",
					Title:      fmt.Sprintf("%s 有 %d 笔本息待核对", loan.Name, needsRev),
					Detail:     "关联银行流水金额已变化，请核对本息拆分",
					Date:       asOfDate,
					TargetPath: "/ledger/assets/debts",
				})
			}
			// F08: pick earliest unpaid scheduled period & monthly installment for auto loans
			dueDate := ""
			dueAmount := rem
			if loan.Mode == "auto" {
				var adjs []LoanAdjustment
				for _, adj := range data.loanAdjustments {
					if adj.LoanID == loan.ID {
						adjs = append(adjs, adj)
					}
				}
				sched := BuildLoanSchedule(loan, reps, adjs)
				for _, s := range sched {
					if !s.Paid {
						dueDate = s.DueDate
						dueAmount = s.TotalMinor
						break
					}
				}
			} else if loan.NextDueDate != nil && *loan.NextDueDate != "" {
				dueDate = *loan.NextDueDate
			}
			if dueDate != "" {
				diff := daysBetween(asOfDate, dueDate)
				if diff < 0 {
					amt := dueAmount
					res.Todos = append(res.Todos, AssetTodo{
						ID:          "loan-due-" + loan.ID,
						Priority:    "overdue",
						Kind:        "loan_due",
						Title:       fmt.Sprintf("%s 当期还款已逾期", loan.Name),
						Detail:      fmt.Sprintf("应还日 %s（逾期 %d 天）", dueDate, -diff),
						Date:        dueDate,
						AmountMinor: &amt,
						Currency:    loan.Currency,
						TargetPath:  "/ledger/assets/debts",
					})
				} else if diff <= 7 {
					amt := dueAmount
					res.Todos = append(res.Todos, AssetTodo{
						ID:          "loan-due-" + loan.ID,
						Priority:    "upcoming",
						Kind:        "loan_due",
						Title:       fmt.Sprintf("%s 临近还款日", loan.Name),
						Detail:      fmt.Sprintf("应还日 %s（%d 天后）", dueDate, diff),
						Date:        dueDate,
						AmountMinor: &amt,
						Currency:    loan.Currency,
						TargetPath:  "/ledger/assets/debts",
					})
				}
			}
		}
	}

	// 3. Receivables (asset)
	for _, rec := range data.receivables {
		evaluated, active := evaluateReceivableOn(rec, data.receivableEvents, asOfDate)
		if !active || evaluated.RemainingMinor <= 0 {
			continue
		}
		rem := evaluated.RemainingMinor
		item := AssetItem{
			ID:            rec.ID,
			SourceType:    "receivable",
			Name:          rec.Counterparty,
			Category:      "receivable",
			SubLabel:      receivableKindLabel(rec.Kind),
			Institution:   "",
			Side:          "asset",
			Currency:      rec.Currency,
			OriginalMinor: rem,
			ValuationDate: asOfDate,
		}
		convertItem(&item)
		res.Items = append(res.Items, item)

		if includeTodos && rec.DueDate != nil && *rec.DueDate != "" {
			diff := daysBetween(asOfDate, *rec.DueDate)
			if diff < 0 {
				amt := rem
				res.Todos = append(res.Todos, AssetTodo{
					ID:          "rec-due-" + rec.ID,
					Priority:    "overdue",
					Kind:        "receivable_due",
					Title:       fmt.Sprintf("应收款「%s」已逾期 %d 天", rec.Counterparty, -diff),
					Detail:      fmt.Sprintf("到期日 %s", *rec.DueDate),
					Date:        *rec.DueDate,
					AmountMinor: &amt,
					Currency:    rec.Currency,
					TargetPath:  "/ledger/assets/debts",
				})
			} else if diff <= 7 {
				amt := rem
				res.Todos = append(res.Todos, AssetTodo{
					ID:          "rec-due-" + rec.ID,
					Priority:    "upcoming",
					Kind:        "receivable_due",
					Title:       fmt.Sprintf("应收款「%s」临近到期", rec.Counterparty),
					Detail:      fmt.Sprintf("到期日 %s", *rec.DueDate),
					Date:        *rec.DueDate,
					AmountMinor: &amt,
					Currency:    rec.Currency,
					TargetPath:  "/ledger/assets/debts",
				})
			}
		}
	}

	// 4. Investments (asset)
	for _, acc := range data.invAccounts {
		if acc.OpeningDate > asOfDate {
			continue
		}
		eval, _ := evaluateInvestmentAccountOn(acc, asOfDate, data.investmentHistory)
		subLabel := "简单估值"
		if acc.Mode == "detailed" {
			subLabel = "详细持仓"
		}
		item := AssetItem{
			ID:            acc.ID,
			SourceType:    "investment",
			Name:          acc.Name,
			Category:      "investment",
			SubLabel:      subLabel,
			Institution:   acc.Institution,
			Side:          "asset",
			Currency:      acc.Currency,
			ValuationDate: eval.ValuationDate,
		}
		if eval.TotalValueMinor == nil {
			item.MissingValue = true
			item.StatusReason = "待补价"
			if acc.Mode == "simple" {
				item.StatusReason = "待录入初始估值"
			}
		} else {
			item.OriginalMinor = *eval.TotalValueMinor
			if eval.StaleQuoteCount > 0 {
				item.Stale = true
				item.StatusReason = fmt.Sprintf("%d 项持仓报价非当日", eval.StaleQuoteCount)
				res.StaleCount += eval.StaleQuoteCount
			}
		}
		convertItem(&item)
		res.Items = append(res.Items, item)

		if includeTodos && (eval.MissingQuoteCount > 0 || eval.StaleQuoteCount > 0 || (acc.Mode == "simple" && eval.TotalValueMinor == nil)) {
			res.Todos = append(res.Todos, AssetTodo{
				ID:         "inv-quote-" + acc.ID,
				Priority:   "review",
				Kind:       "quote_stale",
				Title:      fmt.Sprintf("投资账户「%s」行情待更新", acc.Name),
				Detail:     item.StatusReason,
				Date:       asOfDate,
				TargetPath: "/ledger/assets/investments",
			})
		}
	}

	// 5. Physical Assets (asset)
	for _, pa := range data.physicalAssets {
		var pVals []PhysicalValuation
		for _, v := range data.physicalVals {
			if v.AssetID == pa.ID {
				pVals = append(pVals, v)
			}
		}
		_, owned, valDate, valSource, active := ComputePhysicalValue(pa, pVals, asOfDate)
		if !active {
			continue
		}
		subLabel := "手动估值"
		if valSource == "depreciation" {
			subLabel = "折旧估算"
		}
		item := AssetItem{
			ID:            pa.ID,
			SourceType:    "physical",
			Name:          pa.Name,
			Category:      "physical",
			SubLabel:      subLabel,
			Institution:   physicalCategoryLabel(pa.Category),
			Side:          "asset",
			Currency:      pa.Currency,
			OriginalMinor: owned,
			ValuationDate: valDate,
		}
		convertItem(&item)
		res.Items = append(res.Items, item)
	}

	// Aggregate totals and per-currency conversion table
	byCcy := make(map[string]*CurrencyConversionRow)
	for _, item := range res.Items {
		if item.MissingValue {
			continue
		}
		row := byCcy[item.Currency]
		if row == nil {
			row = &CurrencyConversionRow{Currency: item.Currency}
			byCcy[item.Currency] = row
		}
		if item.Side == "asset" {
			row.AssetOrigMinor += item.OriginalMinor
		} else {
			row.LiabOrigMinor += item.OriginalMinor
		}

		if item.Currency == cny && item.CNYMinor != nil {
			if item.Side == "asset" {
				res.CNYAssetsMinor += *item.CNYMinor
			} else {
				res.CNYLiabilitiesMinor += *item.CNYMinor
			}
		}
		if item.CNYMinor != nil {
			v := *item.CNYMinor
			if item.Side == "asset" {
				res.TotalAssetsMinor += v
				switch item.SourceType {
				case "account":
					res.CashAssetsMinor += v
				case "investment":
					res.InvestmentAssetsMinor += v
				case "receivable":
					res.ReceivableAssetsMinor += v
				case "physical":
					res.PhysicalAssetsMinor += v
				}
			} else {
				res.TotalLiabilitiesMinor += v
				if item.SourceType == "loan" {
					res.LoanDebtMinor += v
				} else {
					res.ShortTermDebtMinor += v
				}
			}
		}
	}
	res.CNYNetWorthMinor = res.CNYAssetsMinor - res.CNYLiabilitiesMinor
	res.TotalNetWorthMinor = res.TotalAssetsMinor - res.TotalLiabilitiesMinor

	ccyOrder := []string{"CNY", "USD", "EUR", "JPY", "HKD"}
	for _, ccy := range ccyOrder {
		row := byCcy[ccy]
		if row == nil {
			continue
		}
		row.NetOrigMinor = row.AssetOrigMinor - row.LiabOrigMinor
		if ccy == cny {
			v := row.NetOrigMinor
			row.NetCNYMinor = &v
			row.EffectiveRate = "1"
			row.RateDate = asOfDate
			row.Source = "base"
		} else {
			fx := fxMap[ccy]
			row.EffectiveRate = fx.EffectiveRate
			row.RateDate = fx.RateDate
			row.Source = fx.Source
			row.StaleDays = fx.StaleDays
			row.Expired = fx.Expired
			row.Missing = fx.Missing
			if !fx.Missing && !fx.Expired {
				if conv, err := convertToCNYMinor(ccy, row.NetOrigMinor, fx.EffectiveRate); err == nil {
					row.NetCNYMinor = &conv
				}
				if fx.StaleDays > 0 {
					row.StatusReason = fmt.Sprintf("沿用 %s 汇率", fx.RateDate)
				}
			} else if fx.Expired {
				row.StatusReason = fmt.Sprintf("汇率已过期（%s）", fx.RateDate)
				if includeTodos {
					res.Todos = append(res.Todos, AssetTodo{
						ID:         "fx-exp-" + ccy,
						Priority:   "review",
						Kind:       "fx_expired",
						Title:      fmt.Sprintf("%s 汇率已过期", ccy),
						Detail:     fmt.Sprintf("最后有效报价 %s，已超过 7 天，暂未计入总净资产", fx.RateDate),
						Date:       fx.RateDate,
						TargetPath: "/ledger/assets/fx",
					})
				}
			} else {
				row.StatusReason = "缺少汇率，请前往汇率管理更新"
				if includeTodos {
					res.Todos = append(res.Todos, AssetTodo{
						ID:         "fx-miss-" + ccy,
						Priority:   "review",
						Kind:       "fx_expired",
						Title:      fmt.Sprintf("缺少 %s 汇率", ccy),
						Detail:     "外币余额暂未计入总净资产",
						Date:       asOfDate,
						TargetPath: "/ledger/assets/fx",
					})
				}
			}
		}
		res.Conversions = append(res.Conversions, *row)
	}

	// Sort todos: overdue -> upcoming -> review
	priorityRank := map[string]int{"overdue": 0, "upcoming": 1, "review": 2}
	slices.SortFunc(res.Todos, func(a, b AssetTodo) int {
		if priorityRank[a.Priority] != priorityRank[b.Priority] {
			return priorityRank[a.Priority] - priorityRank[b.Priority]
		}
		return strings.Compare(a.Date, b.Date)
	})

	return res
}

func receivableKindLabel(kind string) string {
	switch kind {
	case "loan_out":
		return "借出款"
	case "deposit":
		return "押金"
	case "advance":
		return "垫付款"
	default:
		return "应收款"
	}
}

func physicalCategoryLabel(cat string) string {
	switch cat {
	case "property":
		return "房产"
	case "vehicle":
		return "车辆"
	case "electronics":
		return "电子设备"
	case "valuables":
		return "贵重物品"
	default:
		return "其他实物"
	}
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
		startOv := computeOverviewOn(res.Book, startDate, data, false)
		endOv := computeOverviewOn(res.Book, endDate, data, false)
		if startOv.PartialTotal {
			res.Complete = false
			res.MissingReasons = append(res.MissingReasons, fmt.Sprintf("起始日（%s）存在未折算外币或缺失估值", startDate))
		}
		if endOv.PartialTotal {
			res.Complete = false
			res.MissingReasons = append(res.MissingReasons, fmt.Sprintf("结束日（%s）存在未折算外币或缺失估值", endDate))
		}
		res.StartNetWorthMinor = startOv.TotalNetWorthMinor
		res.EndNetWorthMinor = endOv.TotalNetWorthMinor
		if res.Complete {
			netDelta := res.EndNetWorthMinor - res.StartNetWorthMinor
			res.NetChangeMinor = &netDelta
			if res.StartNetWorthMinor > 0 {
				pct := math.Round(float64(netDelta)/float64(res.StartNetWorthMinor)*10000) / 100
				res.GrowthRatePct = &pct
			}
		}

		// 1. Income - Expense (excluding principal transfers, including loan interest)
		inc, exp, err := periodCashflowSummary(ctx, tx, bookID, startDate, endDate, true)
		if err != nil {
			return res, err
		}
		cashflowNet := inc - exp

		// 2. Opening & scope adjustments (accounts opened, opening receivables/loans/physical added in (start, end])
		var scopeAdj int64
		for _, snap := range data.accountSnapshots[endDate] {
			if snap.Account.OpeningDate > startDate && snap.Account.OpeningDate <= endDate && snap.Account.Currency == cny {
				if snap.Account.Kind == "credit" {
					scopeAdj -= snap.Account.OpeningAmountMinor
				} else {
					scopeAdj += snap.Account.OpeningAmountMinor
				}
			}
		}
		for _, pa := range data.physicalAssets {
			if pa.AcquisitionMode == "opening" && pa.AcquiredDate > startDate && pa.AcquiredDate <= endDate && pa.Currency == cny {
				ratio := pa.OwnershipRatioBps
				if ratio <= 0 || ratio > 10000 {
					ratio = 10000
				}
				scopeAdj += roundMinor(float64(pa.InitialValueMinor) * float64(ratio) / 10000.0)
			}
		}
		for _, rec := range data.receivables {
			if rec.IsOpening && rec.StartDate > startDate && rec.StartDate <= endDate && rec.Currency == cny {
				scopeAdj += rec.PrincipalMinor
			}
		}
		for _, loan := range data.loans {
			if loan.StartDate > startDate && loan.StartDate <= endDate && loan.Currency == cny {
				scopeAdj -= loan.InitialPrincipalMinor
			}
		}

		// 3. Physical depreciation & valuation / disposal adjustments
		var physDep int64
		var otherVal int64
		for _, pa := range data.physicalAssets {
			if pa.Currency != cny {
				continue
			}
			var pVals []PhysicalValuation
			for _, v := range data.physicalVals {
				if v.AssetID == pa.ID {
					pVals = append(pVals, v)
				}
			}
			_, ownedStart, _, _, activeStart := ComputePhysicalValue(pa, pVals, startDate)
			_, ownedEnd, _, valSrcEnd, activeEnd := ComputePhysicalValue(pa, pVals, endDate)
			if activeStart && activeEnd {
				delta := ownedEnd - ownedStart
				if valSrcEnd == "depreciation" && delta < 0 {
					physDep += delta
				} else {
					otherVal += delta
				}
			} else if activeStart && !activeEnd && pa.DisposalDate != nil && *pa.DisposalDate > startDate && *pa.DisposalDate <= endDate {
				netProceeds := pa.DisposalProceedsMinor - pa.DisposalFeeMinor
				otherVal += netProceeds - ownedStart
			}
		}

		startFX := resolveFXForDate(data.fxRates, startDate)
		endFX := resolveFXForDate(data.fxRates, endDate)
		missingFX := make(map[string]bool)
		convertAt := func(currency string, amount int64, rates map[string]FXRateSummary) int64 {
			if currency == cny || amount == 0 {
				return amount
			}
			rate, ok := rates[currency]
			if !ok || rate.Missing || rate.Expired {
				missingFX[currency] = true
				return 0
			}
			converted, err := convertToCNYMinor(currency, amount, rate.EffectiveRate)
			if err != nil {
				missingFX[currency] = true
			}
			return converted
		}

		// Isolate the original currency gain before applying the opening rate.
		investmentCurrency := make(map[string]string, len(data.invAccounts))
		for _, account := range data.invAccounts {
			investmentCurrency[account.ID] = account.Currency
		}
		investmentDelta := make(map[string]int64)
		for _, item := range startOv.Items {
			if item.SourceType == "investment" && !item.MissingValue {
				investmentDelta[item.Currency] -= item.OriginalMinor
			}
		}
		for _, item := range endOv.Items {
			if item.SourceType == "investment" && !item.MissingValue {
				investmentDelta[item.Currency] += item.OriginalMinor
			}
		}
		for _, transfer := range data.invTransfers {
			if transfer.Date > startDate && transfer.Date <= endDate {
				currency := investmentCurrency[transfer.InvestmentAccountID]
				if transfer.Direction == "in" {
					investmentDelta[currency] -= transfer.AmountMinor
				} else {
					investmentDelta[currency] += transfer.AmountMinor
				}
			}
		}
		var invChange int64
		for currency, delta := range investmentDelta {
			invChange += convertAt(currency, delta, startFX)
		}

		var fxImpact int64
		for _, row := range endOv.Conversions {
			if row.Currency == cny || row.NetOrigMinor == 0 {
				continue
			}
			atStart := convertAt(row.Currency, row.NetOrigMinor, startFX)
			atEnd := convertAt(row.Currency, row.NetOrigMinor, endFX)
			if !missingFX[row.Currency] {
				fxImpact += atEnd - atStart
			}
		}

		receivableCurrency := make(map[string]string, len(data.receivables))
		for _, receivable := range data.receivables {
			receivableCurrency[receivable.ID] = receivable.Currency
		}
		var recLoss int64
		for _, event := range data.receivableEvents {
			if event.Date <= startDate || event.Date > endDate {
				continue
			}
			currency := receivableCurrency[event.ReceivableID]
			switch event.Kind {
			case "writeoff":
				recLoss -= convertAt(currency, event.AmountMinor, startFX)
			case "recover":
				recLoss += convertAt(currency, event.AmountMinor, startFX)
			}
		}
		for _, currency := range assetFXCurrencies {
			if missingFX[currency] {
				res.Complete = false
				res.MissingReasons = append(res.MissingReasons, currency+" 缺少变动归因所需的有效汇率")
			}
		}
		if !res.Complete {
			res.NetChangeMinor = nil
			res.GrowthRatePct = nil
		}

		explained := cashflowNet + invChange + fxImpact + physDep + otherVal + scopeAdj + recLoss
		var unreconciled int64
		if res.Complete && res.NetChangeMinor != nil {
			unreconciled = *res.NetChangeMinor - explained
		}

		res.Items = append(res.Items,
			NetWorthChangeItem{Key: "cashflow", Label: "收支结余", AmountMinor: cashflowNet, Detail: "期间净收入扣除日常支出与贷款利息"},
			NetWorthChangeItem{Key: "investment", Label: "投资市值变动", AmountMinor: invChange, Detail: "扣除期间本金转入转出后的投资净变动"},
			NetWorthChangeItem{Key: "fx", Label: "汇兑影响", AmountMinor: fxImpact, Detail: "外币期末净额按期初期末汇率差额计算"},
			NetWorthChangeItem{Key: "depreciation", Label: "实物资产折旧", AmountMinor: physDep, Detail: "开启自动折旧的实物资产期间折旧"},
			NetWorthChangeItem{Key: "valuation", Label: "其他估值与处置调整", AmountMinor: otherVal, Detail: "实物手动重估与处置差额"},
		)
		if recLoss != 0 {
			res.Items = append(res.Items, NetWorthChangeItem{Key: "receivable_loss", Label: "应收款核销/追回", AmountMinor: recLoss, Detail: "押金扣款或坏账核销影响"})
		}
		if scopeAdj != 0 {
			res.Items = append(res.Items, NetWorthChangeItem{Key: "scope", Label: "期初及范围调整", AmountMinor: scopeAdj, Detail: "期间新补录存量资产、负债或期初余额"})
		}
		if res.Complete && unreconciled != 0 {
			res.Items = append(res.Items, NetWorthChangeItem{Key: "unreconciled", Label: "待核对差额", AmountMinor: unreconciled, Detail: "未自动归类的差额，不计入收益"})
		}
		_ = inc
		_ = exp
		return res, nil
	})
}

// --- P2 Financial Health (9 metrics) ---

func (s *Service) FinancialHealth(ctx context.Context, userID, rawDate string) (FinancialHealth, error) {
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return FinancialHealth{}, err
	}
	t, _ := time.Parse(time.DateOnly, asOf)
	// Recent 3 complete months ending before or on asOf
	winEnd := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	winStart := time.Date(winEnd.Year(), winEnd.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0)
	// If asOf is the last day of its month, include current month as the 3rd complete month
	if t.AddDate(0, 0, 1).Month() != t.Month() {
		winEnd = t
		winStart = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0)
	}
	winStartPrev := winStart.AddDate(0, 0, -1).Format(time.DateOnly)
	winStartStr := winStart.Format(time.DateOnly)
	winEndStr := winEnd.Format(time.DateOnly)
	dateRangeLabel := fmt.Sprintf("%s 至 %s", winStartStr, winEndStr)

	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (FinancialHealth, error) {
		res := FinancialHealth{
			Book:           book,
			AsOfDate:       asOf,
			WindowStart:    winStartStr,
			WindowEnd:      winEndStr,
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
		data, err := loadBookAssetData(ctx, tx, bookID, asOf, winStartPrev)
		if err != nil {
			return res, err
		}
		ov := computeOverviewOn(res.Book, asOf, data, false)
		if ov.PartialTotal {
			res.Warnings = append(res.Warnings, "存在未折算外币或缺失估值，依赖全量资产合计的指标已暂停或标注范围")
		}

		// Usable cash: positive cash/bank/wallet accounts (exclude credit deductible, receivables, investment idle cash)
		var usableCash int64
		var shortTermDue int64
		for _, item := range ov.Items {
			if item.CNYMinor == nil {
				continue
			}
			if item.SourceType == "account" && item.Side == "asset" && item.Category != "credit" {
				usableCash += *item.CNYMinor
			}
			if item.SourceType == "account" && item.Side == "liability" {
				shortTermDue += *item.CNYMinor
			}
		}
		res.ShortTermDueMinor = shortTermDue

		// 3-month income, daily expense (excluding loan interest), regular loan payments, prepayments
		inc3m, dailyExp3m, err := periodCashflowSummary(ctx, tx, bookID, winStartPrev, winEndStr, false)
		if err != nil {
			return res, err
		}
		cnyLoanIDs := make(map[string]bool, len(data.loans))
		for _, loan := range data.loans {
			if loan.Currency == cny {
				cnyLoanIDs[loan.ID] = true
			}
		}
		var regLoanTotal3m, prepayTotal3m, loanInterest3m int64
		for _, r := range data.loanRepayments {
			if cnyLoanIDs[r.LoanID] && r.Date >= winStartStr && r.Date <= winEndStr {
				loanInterest3m += r.InterestMinor
				if r.IsPrepayment {
					prepayTotal3m += r.TotalMinor
				} else {
					regLoanTotal3m += r.TotalMinor
				}
			}
		}
		res.PrepaymentMinor = prepayTotal3m
		dailyExp3m = max(0, dailyExp3m)

		avgIncome := float64(inc3m) / 3.0
		avgDailyExp := float64(dailyExp3m) / 3.0
		avgRegLoan := float64(regLoanTotal3m) / 3.0
		avgAllLoan := float64(regLoanTotal3m+prepayTotal3m) / 3.0

		// 1. Core: 现金可用月数
		monthlyBurn := avgDailyExp + avgRegLoan
		netLiquidCash := usableCash - shortTermDue
		m1 := HealthMetric{
			Key:       "cash_runway",
			Title:     "现金可用月数",
			Core:      true,
			Unit:      "months",
			Formula:   "（期末可动用现金 − 近期到期短债）÷ 近三个月平均日常支出与常规月供之和",
			DateRange: dateRangeLabel,
		}
		if netLiquidCash <= 0 {
			zero := 0.0
			m1.NumericValue = &zero
			m1.DisplayValue = "0 个月"
			m1.Status = "warning"
			m1.Explanation = fmt.Sprintf("可动用现金扣除短债后缺口 %.2f 元", float64(-netLiquidCash)/100.0)
		} else if monthlyBurn <= 0 {
			m1.DisplayValue = "暂无支出基数"
			m1.Status = "unavailable"
			m1.Unavailable = "近三个月无日常支出与常规月供记录"
		} else {
			months := math.Round(float64(netLiquidCash)/monthlyBurn*10) / 10
			m1.NumericValue = &months
			m1.DisplayValue = fmt.Sprintf("%.1f 个月", months)
			if months >= 6 {
				m1.Status = "healthy"
			} else if months >= 3 {
				m1.Status = "watch"
			} else {
				m1.Status = "warning"
			}
			m1.Explanation = fmt.Sprintf("可动用现金 %.2f 元，预留短债 %.2f 元，月均刚性支出 %.2f 元",
				float64(usableCash)/100.0, float64(shortTermDue)/100.0, monthlyBurn/100.0)
		}
		res.Metrics = append(res.Metrics, m1)

		// 2. Core: 月均还贷后结余
		surplus := avgIncome - avgDailyExp - avgAllLoan
		surplusYuan := math.Round(surplus) / 100.0
		m2 := HealthMetric{
			Key:          "monthly_surplus",
			Title:        "月均还贷后结余",
			Core:         true,
			Unit:         "cny",
			NumericValue: &surplusYuan,
			DisplayValue: fmt.Sprintf("¥%.2f", surplusYuan),
			Formula:      "月均收入 − 月均日常支出 − 月均实际还贷总额（含提前还款）",
			DateRange:    dateRangeLabel,
			Explanation:  fmt.Sprintf("月均收入 %.2f 元，日常支出 %.2f 元，实际还贷 %.2f 元", avgIncome/100.0, avgDailyExp/100.0, avgAllLoan/100.0),
		}
		if surplus > 0 {
			m2.Status = "healthy"
		} else if surplus == 0 {
			m2.Status = "watch"
		} else {
			m2.Status = "warning"
		}
		res.Metrics = append(res.Metrics, m2)

		// 3. Core: 月供收入比
		m3 := HealthMetric{
			Key:       "dti_ratio",
			Title:     "月供收入比",
			Core:      true,
			Unit:      "pct",
			Formula:   "近三个月常规月供合计 ÷ 同期收入合计（不含一次性提前还款）",
			DateRange: dateRangeLabel,
		}
		if inc3m <= 0 {
			m3.DisplayValue = "—"
			m3.Status = "unavailable"
			m3.Unavailable = "近三个月收入为零，无法计算比率"
		} else {
			pct := math.Round(float64(regLoanTotal3m)/float64(inc3m)*1000) / 10
			m3.NumericValue = &pct
			m3.DisplayValue = fmt.Sprintf("%.1f%%", pct)
			if pct <= 30 {
				m3.Status = "healthy"
			} else if pct <= 50 {
				m3.Status = "watch"
			} else {
				m3.Status = "warning"
			}
			m3.Explanation = fmt.Sprintf("近三个月常规月供 %.2f 元，同期收入 %.2f 元", float64(regLoanTotal3m)/100.0, float64(inc3m)/100.0)
		}
		res.Metrics = append(res.Metrics, m3)

		// 4. Core: 资产负债率
		m4 := HealthMetric{
			Key:       "debt_to_asset",
			Title:     "资产负债率",
			Core:      true,
			Unit:      "pct",
			Formula:   "期末总负债 ÷ 同日总资产",
			DateRange: asOf,
		}
		if ov.PartialTotal {
			m4.DisplayValue = "暂停展示"
			m4.Status = "unavailable"
			m4.Unavailable = "存在未折算外币或缺失估值"
		} else if ov.TotalAssetsMinor <= 0 {
			m4.DisplayValue = "—"
			m4.Status = "unavailable"
			m4.Unavailable = "期末总资产为零"
		} else {
			pct := math.Round(float64(ov.TotalLiabilitiesMinor)/float64(ov.TotalAssetsMinor)*1000) / 10
			m4.NumericValue = &pct
			m4.DisplayValue = fmt.Sprintf("%.1f%%", pct)
			if pct <= 40 {
				m4.Status = "healthy"
			} else if pct <= 60 {
				m4.Status = "watch"
			} else {
				m4.Status = "warning"
			}
			m4.Explanation = fmt.Sprintf("总负债 %.2f 元，总资产 %.2f 元", float64(ov.TotalLiabilitiesMinor)/100.0, float64(ov.TotalAssetsMinor)/100.0)
		}
		res.Metrics = append(res.Metrics, m4)

		// 5. Detail: 流动资产占比
		var liquidInv int64
		for _, acc := range data.invAccounts {
			if acc.LiquidWithin30d {
				eval, _ := evaluateInvestmentAccountOn(acc, asOf, data.investmentHistory)
				if eval.TotalValueMinor != nil && acc.Currency == cny {
					liquidInv += *eval.TotalValueMinor
				}
			}
		}
		liquidTotal := usableCash + liquidInv
		m5 := HealthMetric{
			Key:       "liquid_asset_ratio",
			Title:     "流动资产占比",
			Core:      false,
			Unit:      "pct",
			Formula:   "可动用现金及 30 天内可变现资产 ÷ 总资产",
			DateRange: asOf,
		}
		if ov.PartialTotal || ov.TotalAssetsMinor <= 0 {
			m5.DisplayValue = "—"
			m5.Status = "unavailable"
			m5.Unavailable = "总资产不完整或为零"
		} else {
			pct := math.Round(float64(liquidTotal)/float64(ov.TotalAssetsMinor)*1000) / 10
			m5.NumericValue = &pct
			m5.DisplayValue = fmt.Sprintf("%.1f%%", pct)
			m5.Status = "healthy"
			m5.Explanation = fmt.Sprintf("可动用现金 %.2f 元 + 30天可变现投资 %.2f 元", float64(usableCash)/100.0, float64(liquidInv)/100.0)
		}
		res.Metrics = append(res.Metrics, m5)

		// 6. Detail: 储蓄率
		m6 := HealthMetric{
			Key:       "savings_rate",
			Title:     "储蓄率",
			Core:      false,
			Unit:      "pct",
			Formula:   "同期收支结余（收入 − 净支出与利息）÷ 同期收入",
			DateRange: dateRangeLabel,
		}
		if inc3m <= 0 {
			m6.DisplayValue = "—"
			m6.Status = "unavailable"
			m6.Unavailable = "同期收入不大于零"
		} else {
			savings := inc3m - dailyExp3m - loanInterest3m
			pct := math.Round(float64(savings)/float64(inc3m)*1000) / 10
			m6.NumericValue = &pct
			m6.DisplayValue = fmt.Sprintf("%.1f%%", pct)
			if pct >= 30 {
				m6.Status = "healthy"
			} else if pct >= 10 {
				m6.Status = "watch"
			} else {
				m6.Status = "warning"
			}
			m6.Explanation = fmt.Sprintf("同期收支结余 %.2f 元，收入 %.2f 元", float64(savings)/100.0, float64(inc3m)/100.0)
		}
		res.Metrics = append(res.Metrics, m6)

		// 7. Detail: 净资产增长率 (over 3-month window)
		m7 := HealthMetric{
			Key:       "net_worth_growth",
			Title:     "净资产增长率",
			Core:      false,
			Unit:      "pct",
			Formula:   "（期末净资产 − 期初净资产）÷ 期初净资产",
			DateRange: dateRangeLabel,
		}
		startOv := computeOverviewOn(res.Book, winStartPrev, data, false)
		if ov.PartialTotal || startOv.PartialTotal {
			m7.DisplayValue = "暂停比较"
			m7.Status = "unavailable"
			m7.Unavailable = "期初或期末存在估值缺失"
		} else if startOv.TotalNetWorthMinor <= 0 {
			delta := float64(ov.TotalNetWorthMinor-startOv.TotalNetWorthMinor) / 100.0
			m7.DisplayValue = fmt.Sprintf("变动 ¥%.2f", delta)
			m7.Status = "watch"
			m7.Unavailable = "期初净资产非正，仅展示变动金额"
		} else {
			delta := ov.TotalNetWorthMinor - startOv.TotalNetWorthMinor
			pct := math.Round(float64(delta)/float64(startOv.TotalNetWorthMinor)*1000) / 10
			m7.NumericValue = &pct
			m7.DisplayValue = fmt.Sprintf("%.1f%%", pct)
			if pct >= 0 {
				m7.Status = "healthy"
			} else {
				m7.Status = "watch"
			}
			m7.Explanation = fmt.Sprintf("期初 %.2f 元 → 期末 %.2f 元", float64(startOv.TotalNetWorthMinor)/100.0, float64(ov.TotalNetWorthMinor)/100.0)
		}
		res.Metrics = append(res.Metrics, m7)

		// 8. Detail: 投资收益率 (F06: Time-Weighted Return segmented by external cashflows)
		m8 := HealthMetric{
			Key:       "investment_return",
			Title:     "投资收益率",
			Core:      false,
			Unit:      "pct",
			Formula:   "仅汇总详细持仓账户，按外部资金流分段连乘（日终价按日末资金流估算）",
			DateRange: dateRangeLabel,
		}
		var detPnL int64
		var detailedAccounts []InvestmentAccount
		for _, acc := range data.invAccounts {
			if acc.Mode == "detailed" && acc.OpeningDate <= asOf && acc.Currency == cny {
				detailedAccounts = append(detailedAccounts, acc)
			}
		}
		if len(detailedAccounts) == 0 {
			m8.DisplayValue = "—"
			m8.Status = "unavailable"
			m8.Unavailable = "暂无详细持仓投资账户"
		} else {
			evalPortfolioOn := func(day string) (int64, bool) {
				var total int64
				for _, acc := range detailedAccounts {
					if acc.OpeningDate > day {
						continue
					}
					ev, _ := evaluateInvestmentAccountOn(acc, day, data.investmentHistory)
					if ev.TotalValueMinor == nil {
						return 0, false
					}
					total += *ev.TotalValueMinor
				}
				return total, true
			}
			for _, acc := range detailedAccounts {
				ev, _ := evaluateInvestmentAccountOn(acc, asOf, data.investmentHistory)
				detPnL += ev.RealizedPnLMinor + ev.UnrealizedPnLMinor
			}
			// Collect distinct external transfer dates in (winStartPrev, winEndStr]
			flowByDate := make(map[string]int64)
			detIDs := make(map[string]bool, len(detailedAccounts))
			for _, a := range detailedAccounts {
				detIDs[a.ID] = true
			}
			for _, tr := range data.invTransfers {
				if detIDs[tr.InvestmentAccountID] && tr.Date > winStartPrev && tr.Date <= winEndStr {
					if tr.Direction == "in" {
						flowByDate[tr.Date] += tr.AmountMinor
					} else {
						flowByDate[tr.Date] -= tr.AmountMinor
					}
				}
			}
			segDates := make([]string, 0, len(flowByDate)+1)
			for d := range flowByDate {
				segDates = append(segDates, d)
			}
			slices.Sort(segDates)
			if len(segDates) == 0 || segDates[len(segDates)-1] != winEndStr {
				segDates = append(segDates, winEndStr)
			}
			segments := make([]TWRSegment, 0, len(segDates))
			vStart, validTWR := evalPortfolioOn(winStartPrev)
			for _, curDate := range segDates {
				if !validTWR || vStart <= 0 {
					validTWR = false
					break
				}
				vEnd, ok := evalPortfolioOn(curDate)
				if !ok {
					validTWR = false
					break
				}
				segments = append(segments, TWRSegment{
					StartValueMinor: vStart,
					EndValueMinor:   vEnd,
					NetFlowEndMinor: flowByDate[curDate],
				})
				vStart = vEnd
			}
			if pct, ok := ComputeInvestmentTWR(segments); validTWR && ok {
				m8.NumericValue = &pct
				m8.DisplayValue = fmt.Sprintf("%.1f%%", pct)
				if pct >= 0 {
					m8.Status = "healthy"
				} else {
					m8.Status = "watch"
				}
				m8.Explanation = fmt.Sprintf("覆盖 %d 个详细持仓账户（按日末资金流估算，分段连乘）", len(detailedAccounts))
			} else {
				m8.DisplayValue = fmt.Sprintf("收益 ¥%.2f", float64(detPnL)/100.0)
				m8.Status = "watch"
				m8.Unavailable = "窗口期初为零或缺少关键估值点，仅展示可核实累计收益"
			}
		}
		res.Metrics = append(res.Metrics, m8)

		// 9. Detail: 各类资产占比
		m9 := HealthMetric{
			Key:          "asset_allocation",
			Title:        "各类资产占比",
			Core:         false,
			Unit:         "breakdown",
			DisplayValue: fmt.Sprintf("共 %d 类", 4),
			Status:       "healthy",
			Formula:      "各类资产同日估值 ÷ 同日总资产",
			DateRange:    asOf,
			Explanation:  "已估值范围内的资产构成",
		}
		if ov.TotalAssetsMinor > 0 {
			classes := []struct {
				key, label string
				amt        int64
			}{
				{"cash", "资金账户", ov.CashAssetsMinor},
				{"investment", "投资资产", ov.InvestmentAssetsMinor},
				{"receivable", "应收款", ov.ReceivableAssetsMinor},
				{"physical", "实物资产", ov.PhysicalAssetsMinor},
			}
			for _, c := range classes {
				if c.amt > 0 {
					pct := math.Round(float64(c.amt)/float64(ov.TotalAssetsMinor)*1000) / 10
					res.AssetBreakdown = append(res.AssetBreakdown, AssetClassShare{
						Key:         c.key,
						Label:       c.label,
						AmountMinor: c.amt,
						SharePct:    pct,
					})
				}
			}
		} else {
			m9.DisplayValue = "—"
			m9.Status = "unavailable"
			m9.Unavailable = "暂无已估值资产"
		}
		res.Metrics = append(res.Metrics, m9)

		return res, nil
	})
}

// RefreshAllBooksFXRates fetches daily dual-source (CFETS + ECB) rates once and upserts auto_rate
// for all books without overwriting any user manual overrides.
func (s *Service) RefreshAllBooksFXRates(ctx context.Context) (int, error) {
	batch, err := fetchDualSourceFXRates(ctx)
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
