package ledger

import (
	"fmt"
	"math"
)

type periodCashflow struct {
	IncomeMinor  int64
	ExpenseMinor int64
}

func computeNetWorthChange(
	book Book,
	startDate, endDate string,
	data bookAssetData,
	cashflow periodCashflow,
) NetWorthChange {
	res := NetWorthChange{
		Book:           book,
		StartDate:      startDate,
		EndDate:        endDate,
		Complete:       true,
		MissingReasons: []string{},
		Items:          []NetWorthChangeItem{},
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
	cashflowNet := cashflow.IncomeMinor - cashflow.ExpenseMinor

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
		pVals := data.physicalValsByAsset[pa.ID]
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

	var recLoss int64
	for _, receivable := range data.receivables {
		for _, event := range data.receivableEventsByRec[receivable.ID] {
			if event.Date <= startDate || event.Date > endDate {
				continue
			}
			switch event.Kind {
			case "writeoff":
				recLoss -= convertAt(receivable.Currency, event.AmountMinor, startFX)
			case "recover":
				recLoss += convertAt(receivable.Currency, event.AmountMinor, startFX)
			}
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
	return res
}
