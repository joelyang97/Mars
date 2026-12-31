package ledger

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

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
		reps := data.loanRepaymentsByLoan[loan.ID]
		needsRev := 0
		for _, r := range reps {
			if r.NeedsReview {
				needsRev++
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
				sched := BuildLoanSchedule(loan, reps, data.loanAdjustmentsByLoan[loan.ID])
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
		evaluated, active := evaluateReceivableOn(rec, data.receivableEventsByRec[rec.ID], asOfDate)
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
		_, owned, valDate, valSource, active := ComputePhysicalValue(pa, data.physicalValsByAsset[pa.ID], asOfDate)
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
