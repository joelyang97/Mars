package ledger

import (
	"fmt"
	"math"
	"slices"
	"time"
)

type financialHealthWindow struct {
	StartPrev string
	Start     string
	End       string
}

func buildFinancialHealthWindow(asOf string) financialHealthWindow {
	t, _ := time.Parse(time.DateOnly, asOf)
	// Recent 3 complete months ending before or on asOf
	winEnd := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	winStart := time.Date(winEnd.Year(), winEnd.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0)
	// If asOf is the last day of its month, include current month as the 3rd complete month
	if t.AddDate(0, 0, 1).Month() != t.Month() {
		winEnd = t
		winStart = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0)
	}
	return financialHealthWindow{
		StartPrev: winStart.AddDate(0, 0, -1).Format(time.DateOnly),
		Start:     winStart.Format(time.DateOnly),
		End:       winEnd.Format(time.DateOnly),
	}
}

func computeFinancialHealth(
	book Book,
	asOf string,
	window financialHealthWindow,
	data bookAssetData,
	cashflow3m periodCashflow,
) FinancialHealth {
	winStartPrev := window.StartPrev
	winStartStr := window.Start
	winEndStr := window.End
	dateRangeLabel := fmt.Sprintf("%s 至 %s", winStartStr, winEndStr)

	res := FinancialHealth{
		Book:           book,
		AsOfDate:       asOf,
		WindowStart:    winStartStr,
		WindowEnd:      winEndStr,
		Metrics:        make([]HealthMetric, 0, 9),
		AssetBreakdown: make([]AssetClassShare, 0),
		Warnings:       make([]string, 0),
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
	inc3m := cashflow3m.IncomeMinor
	dailyExp3m := max(0, cashflow3m.ExpenseMinor)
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

	return res
}
