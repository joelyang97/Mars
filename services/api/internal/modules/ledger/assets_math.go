package ledger

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
)

// --- Loan Amortization & Schedule Math ---

func parseDecimalRat(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(s)
	return r, ok
}

func formatDecimalRat(r *big.Rat, decimals int) string {
	if r == nil {
		return "0"
	}
	s := r.FloatString(decimals)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

func addMonthsDate(dateStr string, months int) string {
	t, err := time.Parse(time.DateOnly, dateStr)
	if err != nil {
		return dateStr
	}
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, months, 0)
	lastDay := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(t.Day(), lastDay)-1).Format(time.DateOnly)
}

func roundMinor(v float64) int64 {
	return int64(math.Round(v))
}

// ComputeLoanRemaining calculates remaining principal on or before asOfDate.
func ComputeLoanRemaining(loan Loan, repayments []LoanRepayment, asOfDate string) int64 {
	if loan.StartDate > asOfDate {
		return 0
	}
	rem := loan.InitialPrincipalMinor
	for _, rep := range repayments {
		if rep.Date <= asOfDate {
			rem -= rep.PrincipalMinor
		}
	}
	if rem < 0 {
		return 0
	}
	return rem
}

// BuildLoanSchedule generates the repayment schedule for an auto-mode loan,
// honoring already-paid repayments and any prepayment/rate adjustments.
func BuildLoanSchedule(loan Loan, repayments []LoanRepayment, adjustments []LoanAdjustment) []LoanScheduleItem {
	if loan.Mode != "auto" || loan.TotalPeriods <= 0 {
		return []LoanScheduleItem{}
	}
	baseDate := loan.StartDate
	if loan.NextDueDate != nil && *loan.NextDueDate != "" {
		baseDate = *loan.NextDueDate
	}

	paidByPeriod := make(map[int]LoanRepayment)
	var prepayments []LoanRepayment
	for _, r := range repayments {
		if r.PeriodNo > 0 && !r.IsPrepayment {
			paidByPeriod[r.PeriodNo] = r
		} else if r.IsPrepayment {
			prepayments = append(prepayments, r)
		}
	}

	adjSorted := slices.Clone(adjustments)
	slices.SortFunc(adjSorted, func(a, b LoanAdjustment) int {
		if a.EffectiveDate != b.EffectiveDate {
			return strings.Compare(a.EffectiveDate, b.EffectiveDate)
		}
		return strings.Compare(a.ID, b.ID)
	})

	annualRate, _ := strconv.ParseFloat(loan.AnnualRate, 64)
	monthlyRate := annualRate / 100.0 / 12.0
	remaining := loan.InitialPrincipalMinor
	remainingPeriods := loan.TotalPeriods
	schedule := make([]LoanScheduleItem, 0, loan.TotalPeriods)
	appliedAdj := make(map[string]bool)
	appliedPrepay := make(map[string]bool)

	var fixedMonthlyPayment float64
	calcEqualInstallment := func(principal int64, rate float64, n int) float64 {
		if n <= 0 || principal <= 0 {
			return 0
		}
		if rate <= 0 {
			return float64(principal) / float64(n)
		}
		pow := math.Pow(1+rate, float64(n))
		return float64(principal) * rate * pow / (pow - 1)
	}
	if loan.RepaymentMethod == "equal_installment" {
		fixedMonthlyPayment = calcEqualInstallment(remaining, monthlyRate, remainingPeriods)
	}

	period := 1
	maxPeriods := loan.TotalPeriods + 240
	for remaining > 0 && remainingPeriods > 0 && period <= maxPeriods {
		dueDate := addMonthsDate(baseDate, period-1)

		// Apply any prepayments dated before or on dueDate
		for _, p := range prepayments {
			if !appliedPrepay[p.ID] && p.Date <= dueDate {
				remaining -= p.PrincipalMinor
				if remaining < 0 {
					remaining = 0
				}
				appliedPrepay[p.ID] = true
			}
		}

		// Apply adjustments effective on or before dueDate
		for _, adj := range adjSorted {
			if appliedAdj[adj.ID] || adj.EffectiveDate > dueDate {
				continue
			}
			appliedAdj[adj.ID] = true
			if adj.NewAnnualRate != "" {
				if parsed, err := strconv.ParseFloat(adj.NewAnnualRate, 64); err == nil && parsed >= 0 {
					annualRate = parsed
					monthlyRate = annualRate / 100.0 / 12.0
				}
			}
			if adj.NewRemainingPeriods > 0 {
				remainingPeriods = adj.NewRemainingPeriods
			}
			if loan.RepaymentMethod == "equal_installment" {
				if adj.Strategy == "shorten_term" && fixedMonthlyPayment > 0 && remaining > 0 {
					// Keep payment, compute shortened remaining periods
					if monthlyRate <= 0 {
						remainingPeriods = int(math.Ceil(float64(remaining) / fixedMonthlyPayment))
					} else if fixedMonthlyPayment > float64(remaining)*monthlyRate {
						n := -math.Log(1-float64(remaining)*monthlyRate/fixedMonthlyPayment) / math.Log(1+monthlyRate)
						remainingPeriods = max(1, int(math.Ceil(n)))
					}
				} else {
					fixedMonthlyPayment = calcEqualInstallment(remaining, monthlyRate, remainingPeriods)
				}
			}
		}

		if remaining <= 0 {
			break
		}

		if paid, ok := paidByPeriod[period]; ok {
			remaining -= paid.PrincipalMinor
			if remaining < 0 {
				remaining = 0
			}
			schedule = append(schedule, LoanScheduleItem{
				PeriodNo:       period,
				DueDate:        paid.Date,
				PrincipalMinor: paid.PrincipalMinor,
				InterestMinor:  paid.InterestMinor,
				TotalMinor:     paid.TotalMinor,
				RemainingMinor: remaining,
				Paid:           true,
				RepaymentID:    paid.ID,
			})
			remainingPeriods--
			period++
			continue
		}

		interest := roundMinor(float64(remaining) * monthlyRate)
		var principal int64
		if remainingPeriods == 1 {
			principal = remaining
		} else if loan.RepaymentMethod == "equal_principal" {
			principal = roundMinor(float64(remaining) / float64(remainingPeriods))
		} else {
			if fixedMonthlyPayment <= 0 {
				fixedMonthlyPayment = calcEqualInstallment(remaining, monthlyRate, remainingPeriods)
			}
			principal = roundMinor(fixedMonthlyPayment) - interest
			if principal < 0 {
				principal = 0
			}
		}
		if principal > remaining {
			principal = remaining
		}
		remaining -= principal
		schedule = append(schedule, LoanScheduleItem{
			PeriodNo:       period,
			DueDate:        dueDate,
			PrincipalMinor: principal,
			InterestMinor:  interest,
			TotalMinor:     principal + interest,
			RemainingMinor: remaining,
			Paid:           false,
		})
		remainingPeriods--
		period++
	}
	return schedule
}

// --- Investment Moving Weighted Average Cost Engine ---

type HoldingPosition struct {
	Quantity           *big.Rat
	CostBasisMinor     int64
	AvgCost            *big.Rat
	RealizedPnLMinor   int64
	DividendTotalMinor int64
	CashDeltaMinor     int64 // net cash impact on investment account from trades
}

// ReplayHoldingTrades replays trades up to asOfDate using moving weighted average cost.
// Returns an error if any sell exceeds available quantity (oversell).
func ReplayHoldingTrades(trades []InvestmentTrade, asOfDate string) (HoldingPosition, error) {
	sorted := make([]InvestmentTrade, 0, len(trades))
	for _, t := range trades {
		if t.Date <= asOfDate {
			sorted = append(sorted, t)
		}
	}
	sortHoldingTrades(sorted)
	return replaySortedHoldingTrades(sorted, cny)
}

func sortHoldingTrades(trades []InvestmentTrade) {
	slices.SortFunc(trades, func(a, b InvestmentTrade) int {
		if a.Date != b.Date {
			return strings.Compare(a.Date, b.Date)
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			if a.CreatedAt.Before(b.CreatedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
}

func replaySortedHoldingTrades(sorted []InvestmentTrade, currency string) (HoldingPosition, error) {
	qty := new(big.Rat)
	costRat := new(big.Rat) // in minor units
	var realized int64
	var dividend int64
	var cashDelta int64

	for _, t := range sorted {
		switch t.Kind {
		case "buy":
			q, ok := parseDecimalRat(t.Quantity)
			if !ok || q.Sign() <= 0 {
				return HoldingPosition{}, validation("买入数量须大于零")
			}
			totalCost := t.AmountMinor + t.FeeMinor
			qty.Add(qty, q)
			costRat.Add(costRat, new(big.Rat).SetInt64(totalCost))
			cashDelta -= totalCost
		case "sell":
			q, ok := parseDecimalRat(t.Quantity)
			if !ok || q.Sign() <= 0 {
				return HoldingPosition{}, validation("卖出数量须大于零")
			}
			if qty.Cmp(q) < 0 {
				return HoldingPosition{}, conflict("ledger_oversell", fmt.Sprintf("%s 的卖出数量超过当前持仓，无法保存", t.Date))
			}
			netProceeds := t.AmountMinor - t.FeeMinor
			var costOut int64
			if qty.Cmp(q) == 0 {
				// Full sell clears rounding remainder
				costOut = ratToMinor(costRat)
				qty = new(big.Rat)
				costRat = new(big.Rat)
			} else {
				// Moving weighted average cost: costOut = costRat * (q / qty)
				ratio := new(big.Rat).Quo(q, qty)
				outRat := new(big.Rat).Mul(costRat, ratio)
				costOut = ratToMinor(outRat)
				qty.Sub(qty, q)
				costRat.Sub(costRat, new(big.Rat).SetInt64(costOut))
				if costRat.Sign() < 0 {
					costRat = new(big.Rat)
				}
			}
			realized += netProceeds - costOut
			cashDelta += netProceeds
		case "dividend":
			netDiv := t.AmountMinor - t.FeeMinor
			dividend += netDiv
			realized += netDiv
			cashDelta += netDiv
		case "split":
			ratio, ok := parseDecimalRat(t.Quantity)
			if !ok || ratio.Sign() <= 0 {
				return HoldingPosition{}, validation("拆股比例须大于零")
			}
			// Total cost unchanged, quantity multiplied by split ratio
			qty.Mul(qty, ratio)
		}
	}

	costMinor := ratToMinor(costRat)
	avgCost := new(big.Rat)
	if qty.Sign() > 0 {
		avgCost.Quo(costRat, qty)
		if currency != "JPY" {
			avgCost.Quo(avgCost, big.NewRat(100, 1))
		}
	}
	return HoldingPosition{
		Quantity:           qty,
		CostBasisMinor:     costMinor,
		AvgCost:            avgCost,
		RealizedPnLMinor:   realized,
		DividendTotalMinor: dividend,
		CashDeltaMinor:     cashDelta,
	}, nil
}

func ratToMinor(r *big.Rat) int64 {
	if r == nil || r.Sign() == 0 {
		return 0
	}
	v, err := strconv.ParseInt(r.FloatString(0), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// ComputeHoldingMarketValue calculates market value in minor units of currency.
func ComputeHoldingMarketValue(currency string, qty *big.Rat, priceStr string) (int64, bool) {
	if qty == nil || qty.Sign() == 0 {
		return 0, true
	}
	price, ok := parseDecimalRat(priceStr)
	if !ok || price.Sign() < 0 {
		return 0, false
	}
	val := new(big.Rat).Mul(qty, price)
	if currency != "JPY" {
		val.Mul(val, big.NewRat(100, 1))
	}
	return ratToMinor(val), true
}

// --- Physical Asset Valuation & Straight-Line Depreciation ---

// ComputePhysicalValue computes the valuation (full and owned share) as of asOfDate.
// Returns (fullMinor, ownedMinor, valDate, valSource, activeOnDate).
func ComputePhysicalValue(asset PhysicalAsset, valuations []PhysicalValuation, asOfDate string) (int64, int64, string, string, bool) {
	if asset.AcquiredDate > asOfDate {
		return 0, 0, "", "", false
	}
	if asset.DisposalDate != nil && *asset.DisposalDate != "" && *asset.DisposalDate <= asOfDate {
		return 0, 0, *asset.DisposalDate, "disposed", false
	}

	// Find latest valuation <= asOfDate
	baseDate := asset.AcquiredDate
	baseValue := asset.InitialValueMinor
	residual := asset.ResidualValueMinor
	months := asset.DepreciationMonths
	source := asset.ValuationMode

	for _, v := range valuations {
		if v.ValuationDate <= asOfDate && v.ValuationDate >= baseDate {
			baseDate = v.ValuationDate
			baseValue = v.ValueMinor
			if v.ResidualValueMinor != nil {
				residual = *v.ResidualValueMinor
			}
			if v.RemainingMonths != nil {
				months = *v.RemainingMonths
			}
			source = v.Source
		}
	}

	val := baseValue
	valDate := baseDate
	valSource := "manual"
	if asset.ValuationMode == "depreciation" && months > 0 && baseValue > residual {
		elapsed := fullMonthsBetween(baseDate, asOfDate)
		if elapsed > 0 {
			if elapsed >= months {
				val = residual
			} else {
				depreciable := baseValue - residual
				dep := roundMinor(float64(depreciable) * float64(elapsed) / float64(months))
				val = max(residual, baseValue-dep)
			}
		}
		valDate = asOfDate
		valSource = "depreciation"
	} else if source != "" {
		valSource = source
	}

	ratio := asset.OwnershipRatioBps
	if ratio <= 0 || ratio > 10000 {
		ratio = 10000
	}
	owned := roundMinor(float64(val) * float64(ratio) / 10000.0)
	return val, owned, valDate, valSource, true
}

func fullMonthsBetween(startDate, endDate string) int {
	t1, err1 := time.Parse(time.DateOnly, startDate)
	t2, err2 := time.Parse(time.DateOnly, endDate)
	if err1 != nil || err2 != nil || t2.Before(t1) {
		return 0
	}
	months := (t2.Year()-t1.Year())*12 + int(t2.Month()-t1.Month())
	if t2.Day() < t1.Day() {
		months--
	}
	if months < 0 {
		return 0
	}
	return months
}

// --- P0 Account Balance Sheet Classification ---

type AccountSnapshot struct {
	Account      Account
	BalanceMinor int64
}

// ClassifyAccountForBalanceSheet splits positive vs negative balances:
// - Positive normal account -> asset
// - Positive credit account -> asset ("可抵扣")
// - Negative credit account -> liability
// - Negative normal account -> liability ("普通账户负余额")
func ClassifyAccountForBalanceSheet(snap AccountSnapshot, asOfDate string) AssetItem {
	a := snap.Account
	bal := snap.BalanceMinor
	item := AssetItem{
		ID:            a.ID,
		SourceType:    "account",
		Name:          a.Name,
		Category:      a.Kind,
		Institution:   a.Institution,
		Currency:      a.Currency,
		ValuationDate: asOfDate,
		AccountID:     a.ID,
		Archived:      a.Archived,
	}
	if bal >= 0 {
		item.Side = "asset"
		item.OriginalMinor = bal
		if a.Kind == "credit" && bal > 0 {
			item.SubLabel = "可抵扣"
		}
	} else {
		item.Side = "liability"
		item.OriginalMinor = -bal
		if a.Kind != "credit" {
			item.SubLabel = "普通账户负余额"
		}
	}
	return item
}

// --- Time-Weighted Return (TWR) ---

type TWRSegment struct {
	StartValueMinor int64
	EndValueMinor   int64
	NetFlowEndMinor int64 // net external cashflow assumed at end of segment
}

// ComputeInvestmentTWR chains period returns: prod((End - NetFlowEnd) / Start) - 1, returning percentage (e.g. 21.0 for 21%).
func ComputeInvestmentTWR(segments []TWRSegment) (float64, bool) {
	if len(segments) == 0 {
		return 0, false
	}
	factor := 1.0
	for _, seg := range segments {
		if seg.StartValueMinor <= 0 {
			return 0, false
		}
		r := float64(seg.EndValueMinor-seg.NetFlowEndMinor-seg.StartValueMinor) / float64(seg.StartValueMinor)
		factor *= (1.0 + r)
	}
	return math.Round((factor-1.0)*10000) / 100, true
}
