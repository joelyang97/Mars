package ledger

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

type BudgetReviewSummary struct {
	HasBaseline                bool   `json:"hasBaseline"`
	PlannedTotalMinor          int64  `json:"plannedTotalMinor"`
	YTDPlannedMinor            int64  `json:"ytdPlannedMinor"`
	RemainingPlannedMinor      int64  `json:"remainingPlannedMinor"`
	EnvelopeTotalMinor         int64  `json:"envelopeTotalMinor"`
	ActualTotalMinor           int64  `json:"actualTotalMinor"`
	BaselineCoveredActualMinor int64  `json:"baselineCoveredActualMinor"`
	UnplannedActualMinor       int64  `json:"unplannedActualMinor"`
	UnplannedCategoryCount     int    `json:"unplannedCategoryCount"`
	VarianceMinor              int64  `json:"varianceMinor"`
	ExecutionRateBps           *int64 `json:"executionRateBps"`
	OverspentCategoryCount     int    `json:"overspentCategoryCount"`
	OverspentMonthCount        int    `json:"overspentMonthCount"`
}

type BudgetReviewTrendPoint struct {
	Month                    string `json:"month"`
	IsFuture                 bool   `json:"isFuture"`
	PlannedMinor             *int64 `json:"plannedMinor"`
	EnvelopeBudgetMinor      *int64 `json:"envelopeBudgetMinor"`
	ActualMinor              *int64 `json:"actualMinor"`
	EndingCarryoverMinor     *int64 `json:"endingCarryoverMinor"`
	BudgetFundsMinor         *int64 `json:"budgetFundsMinor"`
	UnplannedAdjustmentCount int    `json:"unplannedAdjustmentCount"`
	IsOverspent              bool   `json:"isOverspent"`
}

type BudgetReviewCategory struct {
	CategoryID          string `json:"categoryId"`
	Name                string `json:"name"`
	Archived            bool   `json:"archived"`
	PlannedMinor        *int64 `json:"plannedMinor"`
	EnvelopeBudgetMinor int64  `json:"envelopeBudgetMinor"`
	ActualMinor         int64  `json:"actualMinor"`
	VarianceMinor       *int64 `json:"varianceMinor"`
	ExecutionRateBps    *int64 `json:"executionRateBps"`
	IsOverspent         bool   `json:"isOverspent"`
	PlannedMonths       int    `json:"plannedMonths"`
	OverspentMonths     int    `json:"overspentMonths"`
	OnTrackMonths       int    `json:"onTrackMonths"`
}

type BudgetAdjustmentStat struct {
	Count       int   `json:"count"`
	AmountMinor int64 `json:"amountMinor"`
}

type BudgetAdjustmentCategory struct {
	CategoryID                   string `json:"categoryId"`
	Name                         string `json:"name"`
	Archived                     bool   `json:"archived"`
	TotalUnplannedCount          int    `json:"totalUnplannedCount"`
	MoveInCount                  int    `json:"moveInCount"`
	MoveInAmountMinor            int64  `json:"moveInAmountMinor"`
	MoveOutCount                 int    `json:"moveOutCount"`
	MoveOutAmountMinor           int64  `json:"moveOutAmountMinor"`
	CoverOverspendingCount       int    `json:"coverOverspendingCount"`
	CoverOverspendingAmountMinor int64  `json:"coverOverspendingAmountMinor"`
	ReturnCount                  int    `json:"returnCount"`
	ReturnAmountMinor            int64  `json:"returnAmountMinor"`
}

type BudgetReviewAdjustments struct {
	Allocate                  BudgetAdjustmentStat       `json:"allocate"`
	Move                      BudgetAdjustmentStat       `json:"move"`
	CoverOverspending         BudgetAdjustmentStat       `json:"coverOverspending"`
	Return                    BudgetAdjustmentStat       `json:"return"`
	UnplannedTotalCount       int                        `json:"unplannedTotalCount"`
	UnplannedTotalAmountMinor int64                      `json:"unplannedTotalAmountMinor"`
	TopCategories             []BudgetAdjustmentCategory `json:"topCategories"`
}

type BudgetCarryoverCategory struct {
	CategoryID           string `json:"categoryId"`
	Name                 string `json:"name"`
	Archived             bool   `json:"archived"`
	EndingCarryoverMinor int64  `json:"endingCarryoverMinor"`
	NetUsedMinor         int64  `json:"netUsedMinor"`
}

type BudgetStagnantCategory struct {
	CategoryID           string `json:"categoryId"`
	Name                 string `json:"name"`
	Archived             bool   `json:"archived"`
	StagnantStreakMonths int    `json:"stagnantStreakMonths"`
	EndingCarryoverMinor int64  `json:"endingCarryoverMinor"`
	AvgUsageRateBps      int64  `json:"avgUsageRateBps"`
}

type BudgetReviewCarryover struct {
	AsOfMonth                 string                    `json:"asOfMonth"`
	TotalEndingCarryoverMinor int64                     `json:"totalEndingCarryoverMinor"`
	BudgetFundsMinor          int64                     `json:"budgetFundsMinor"`
	CarryoverShareBps         *int64                    `json:"carryoverShareBps"`
	TopCategories             []BudgetCarryoverCategory `json:"topCategories"`
	StagnantCategories        []BudgetStagnantCategory  `json:"stagnantCategories"`
}

type BudgetReview struct {
	Book         Book                     `json:"book"`
	Scope        string                   `json:"scope"`
	Baseline     string                   `json:"baseline"`
	Month        *string                  `json:"month"`
	Year         *int                     `json:"year"`
	CutoffMonth  string                   `json:"cutoffMonth"`
	Summary      BudgetReviewSummary      `json:"summary"`
	MonthlyTrend []BudgetReviewTrendPoint `json:"monthlyTrend"`
	Categories   []BudgetReviewCategory   `json:"categories"`
	Adjustments  BudgetReviewAdjustments  `json:"adjustments"`
	Carryover    BudgetReviewCarryover    `json:"carryover"`
}

func rateBps(numerator, denominator int64) *int64 {
	if denominator <= 0 {
		return nil
	}
	v := int64(math.Round(float64(numerator) * 10000.0 / float64(denominator)))
	return &v
}

func buildAdjustmentsReview(movements []BudgetMovement, catMeta map[string]Category) BudgetReviewAdjustments {
	out := BudgetReviewAdjustments{
		TopCategories: make([]BudgetAdjustmentCategory, 0),
	}
	perCat := make(map[string]*BudgetAdjustmentCategory)
	getCat := func(id string) *BudgetAdjustmentCategory {
		if c, ok := perCat[id]; ok {
			return c
		}
		meta := catMeta[id]
		c := &BudgetAdjustmentCategory{
			CategoryID: id,
			Name:       meta.Name,
			Archived:   meta.Archived,
		}
		perCat[id] = c
		return c
	}

	for _, m := range movements {
		switch m.Kind {
		case "allocate":
			out.Allocate.Count++
			out.Allocate.AmountMinor += m.AmountMinor
		case "move":
			out.Move.Count++
			out.Move.AmountMinor += m.AmountMinor
			out.UnplannedTotalCount++
			out.UnplannedTotalAmountMinor += m.AmountMinor
			if m.FromCategoryID != nil {
				c := getCat(*m.FromCategoryID)
				c.MoveOutCount++
				c.MoveOutAmountMinor += m.AmountMinor
				c.TotalUnplannedCount++
			}
			if m.ToCategoryID != nil {
				c := getCat(*m.ToCategoryID)
				c.MoveInCount++
				c.MoveInAmountMinor += m.AmountMinor
				c.TotalUnplannedCount++
			}
		case "cover_overspending":
			out.CoverOverspending.Count++
			out.CoverOverspending.AmountMinor += m.AmountMinor
			out.UnplannedTotalCount++
			out.UnplannedTotalAmountMinor += m.AmountMinor
			if m.ToCategoryID != nil {
				c := getCat(*m.ToCategoryID)
				c.CoverOverspendingCount++
				c.CoverOverspendingAmountMinor += m.AmountMinor
				c.TotalUnplannedCount++
			}
		case "return":
			out.Return.Count++
			out.Return.AmountMinor += m.AmountMinor
			out.UnplannedTotalCount++
			out.UnplannedTotalAmountMinor += m.AmountMinor
			if m.FromCategoryID != nil {
				c := getCat(*m.FromCategoryID)
				c.ReturnCount++
				c.ReturnAmountMinor += m.AmountMinor
				c.TotalUnplannedCount++
			}
		}
	}
	for _, c := range perCat {
		if c.TotalUnplannedCount > 0 {
			out.TopCategories = append(out.TopCategories, *c)
		}
	}
	slices.SortFunc(out.TopCategories, func(a, b BudgetAdjustmentCategory) int {
		if o := cmp.Compare(b.TotalUnplannedCount, a.TotalUnplannedCount); o != 0 {
			return o
		}
		amtA := a.MoveInAmountMinor + a.MoveOutAmountMinor + a.CoverOverspendingAmountMinor + a.ReturnAmountMinor
		amtB := b.MoveInAmountMinor + b.MoveOutAmountMinor + b.CoverOverspendingAmountMinor + b.ReturnAmountMinor
		if o := cmp.Compare(amtB, amtA); o != 0 {
			return o
		}
		return cmp.Compare(a.CategoryID, b.CategoryID)
	})
	return out
}

func sortReviewCategories(rows []BudgetReviewCategory) {
	slices.SortFunc(rows, func(a, b BudgetReviewCategory) int {
		if a.IsOverspent != b.IsOverspent {
			if a.IsOverspent {
				return -1
			}
			return 1
		}
		if a.IsOverspent && b.IsOverspent && a.VarianceMinor != nil && b.VarianceMinor != nil {
			// 更负的 variance 表示超支额更大，排在前面
			if o := cmp.Compare(*a.VarianceMinor, *b.VarianceMinor); o != 0 {
				return o
			}
		}
		if o := cmp.Compare(b.ActualMinor, a.ActualMinor); o != 0 {
			return o
		}
		return cmp.Compare(a.CategoryID, b.CategoryID)
	})
}

func buildMonthlyBudgetReview(snap Budget, movements []BudgetMovement, baseline string) BudgetReview {
	month := snap.Month
	catMeta := make(map[string]Category, len(snap.Categories))
	for _, c := range snap.Categories {
		catMeta[c.CategoryID] = Category{ID: c.CategoryID, Name: c.Name, Archived: c.Archived}
	}

	var summary BudgetReviewSummary
	rows := make([]BudgetReviewCategory, 0, len(snap.Categories))
	carryoverTop := make([]BudgetCarryoverCategory, 0)
	var totalCarryover int64

	for _, c := range snap.Categories {
		envBudget := c.CarryoverMinor + c.NetAssignedMinor
		summary.EnvelopeTotalMinor += envBudget
		summary.ActualTotalMinor += c.NetUsedMinor

		var baseVal *int64
		if baseline == "envelope" {
			v := envBudget
			baseVal = &v
		} else if c.PlannedMinor != nil {
			v := *c.PlannedMinor
			baseVal = &v
		}

		if c.PlannedMinor != nil {
			summary.PlannedTotalMinor += *c.PlannedMinor
			summary.YTDPlannedMinor += *c.PlannedMinor
		}

		row := BudgetReviewCategory{
			CategoryID:          c.CategoryID,
			Name:                c.Name,
			Archived:            c.Archived,
			PlannedMinor:        c.PlannedMinor,
			EnvelopeBudgetMinor: envBudget,
			ActualMinor:         c.NetUsedMinor,
		}
		if baseVal != nil {
			summary.HasBaseline = true
			summary.BaselineCoveredActualMinor += c.NetUsedMinor
			v := *baseVal - c.NetUsedMinor
			row.VarianceMinor = &v
			row.ExecutionRateBps = rateBps(c.NetUsedMinor, *baseVal)
			row.IsOverspent = c.NetUsedMinor > *baseVal
			row.PlannedMonths = 1
			if row.IsOverspent {
				row.OverspentMonths = 1
				summary.OverspentCategoryCount++
			} else {
				row.OnTrackMonths = 1
			}
		} else {
			summary.UnplannedActualMinor += c.NetUsedMinor
			if c.NetUsedMinor != 0 {
				summary.UnplannedCategoryCount++
			}
		}
		rows = append(rows, row)

		if c.AvailableMinor > 0 {
			totalCarryover += c.AvailableMinor
			carryoverTop = append(carryoverTop, BudgetCarryoverCategory{
				CategoryID:           c.CategoryID,
				Name:                 c.Name,
				Archived:             c.Archived,
				EndingCarryoverMinor: c.AvailableMinor,
				NetUsedMinor:         c.NetUsedMinor,
			})
		}
	}

	var baseTotal int64
	if baseline == "envelope" {
		baseTotal = summary.EnvelopeTotalMinor
		summary.HasBaseline = true
	} else {
		baseTotal = summary.PlannedTotalMinor
	}
	if summary.HasBaseline {
		summary.VarianceMinor = baseTotal - summary.BaselineCoveredActualMinor
		summary.ExecutionRateBps = rateBps(summary.BaselineCoveredActualMinor, baseTotal)
		if summary.BaselineCoveredActualMinor > baseTotal {
			summary.OverspentMonthCount = 1
		}
	}

	sortReviewCategories(rows)
	slices.SortFunc(carryoverTop, func(a, b BudgetCarryoverCategory) int {
		if o := cmp.Compare(b.EndingCarryoverMinor, a.EndingCarryoverMinor); o != 0 {
			return o
		}
		return cmp.Compare(a.CategoryID, b.CategoryID)
	})

	return BudgetReview{
		Book:         snap.Book,
		Scope:        "month",
		Baseline:     baseline,
		Month:        &month,
		CutoffMonth:  month,
		Summary:      summary,
		MonthlyTrend: make([]BudgetReviewTrendPoint, 0),
		Categories:   rows,
		Adjustments:  buildAdjustmentsReview(movements, catMeta),
		Carryover: BudgetReviewCarryover{
			AsOfMonth:                 month,
			TotalEndingCarryoverMinor: totalCarryover,
			BudgetFundsMinor:          snap.BudgetFundsMinor,
			CarryoverShareBps:         rateBps(totalCarryover, snap.BudgetFundsMinor),
			TopCategories:             carryoverTop,
			StagnantCategories:        make([]BudgetStagnantCategory, 0),
		},
	}
}

type annualReviewInput struct {
	Book         Book
	Year         int
	Categories   []Category
	SnapsByMonth map[string]Budget
	PlansByMonth map[string]map[string]int64
	Movements    []BudgetMovement
	Baseline     string
}

func buildAnnualBudgetReview(in annualReviewInput) BudgetReview {
	book, year, categories := in.Book, in.Year, in.Categories
	snapsByMonth, plansByMonth, movements, baseline := in.SnapsByMonth, in.PlansByMonth, in.Movements, in.Baseline
	months := yearMonthStrings(year)
	yearEnd := fmt.Sprintf("%04d-12", year)
	cutoff := yearEnd
	if book.CurrentMonth < cutoff {
		cutoff = book.CurrentMonth
	}

	catMeta := make(map[string]Category, len(categories))
	for _, c := range categories {
		catMeta[c.ID] = c
	}

	// 按月统计计划外调整次数（用于趋势点）
	unplannedByMonth := make(map[string]int)
	var activeMovements []BudgetMovement
	for _, m := range movements {
		if m.Month >= months[0] && m.Month <= cutoff {
			activeMovements = append(activeMovements, m)
			if m.Kind == "move" || m.Kind == "cover_overspending" || m.Kind == "return" {
				unplannedByMonth[m.Month]++
			}
		}
	}

	type catAgg struct {
		cat          Category
		hasPlan      bool
		planTotal    int64
		envTotal     int64
		actualTotal  int64
		planCovered  int64
		plannedM     int
		overspentM   int
		onTrackM     int
		hasActivity  bool
		lastEnding   int64
		lastNetUsed  int64
		monthRecords []struct {
			ending int64
			pool   int64
			used   int64
		}
	}
	aggs := make(map[string]*catAgg, len(categories))
	for _, c := range categories {
		aggs[c.ID] = &catAgg{cat: c}
	}

	var summary BudgetReviewSummary
	trend := make([]BudgetReviewTrendPoint, 0, 12)
	var lastSnap Budget
	hasLastSnap := false

	for _, m := range months {
		isFuture := m > book.CurrentMonth
		monthPlans := plansByMonth[m]
		var monthPlanSum int64
		hasMonthPlan := len(monthPlans) > 0
		for _, amt := range monthPlans {
			monthPlanSum += amt
		}
		summary.PlannedTotalMinor += monthPlanSum

		pt := BudgetReviewTrendPoint{
			Month:    m,
			IsFuture: isFuture,
		}
		if hasMonthPlan {
			v := monthPlanSum
			pt.PlannedMinor = &v
		}

		if isFuture {
			summary.RemainingPlannedMinor += monthPlanSum
			trend = append(trend, pt)
			continue
		}

		summary.YTDPlannedMinor += monthPlanSum
		snap := snapsByMonth[m]
		lastSnap = snap
		hasLastSnap = true

		rowByCat := make(map[string]BudgetCategory, len(snap.Categories))
		for _, row := range snap.Categories {
			rowByCat[row.CategoryID] = row
		}

		var monthEnvSum, monthActSum, monthCarrySum, monthPlanCoveredAct int64
		for _, c := range categories {
			agg := aggs[c.ID]
			row := rowByCat[c.ID]
			envBudget := row.CarryoverMinor + row.NetAssignedMinor
			monthEnvSum += envBudget
			monthActSum += row.NetUsedMinor
			ending := max(0, row.AvailableMinor)
			monthCarrySum += ending

			agg.envTotal += envBudget
			agg.actualTotal += row.NetUsedMinor
			agg.lastEnding = ending
			agg.lastNetUsed += row.NetUsedMinor
			if row.NetUsedMinor != 0 || row.CarryoverMinor != 0 || row.NetAssignedMinor != 0 {
				agg.hasActivity = true
			}
			agg.monthRecords = append(agg.monthRecords, struct {
				ending int64
				pool   int64
				used   int64
			}{
				ending: ending,
				pool:   row.CarryoverMinor + max(0, row.NetAssignedMinor),
				used:   max(0, row.NetUsedMinor),
			})

			plannedAmt, hasCatPlan := monthPlans[c.ID]
			if hasCatPlan {
				agg.hasPlan = true
				agg.planTotal += plannedAmt
				agg.planCovered += row.NetUsedMinor
				agg.hasActivity = true
				monthPlanCoveredAct += row.NetUsedMinor
			}

			if baseline == "envelope" {
				agg.plannedM++
				if row.NetUsedMinor > envBudget {
					agg.overspentM++
				} else {
					agg.onTrackM++
				}
			} else if hasCatPlan {
				agg.plannedM++
				if row.NetUsedMinor > plannedAmt {
					agg.overspentM++
				} else {
					agg.onTrackM++
				}
			}
		}

		summary.EnvelopeTotalMinor += monthEnvSum
		summary.ActualTotalMinor += monthActSum
		if baseline == "envelope" {
			summary.HasBaseline = true
			summary.BaselineCoveredActualMinor += monthActSum
			pt.IsOverspent = monthActSum > monthEnvSum
		} else if hasMonthPlan {
			summary.HasBaseline = true
			summary.BaselineCoveredActualMinor += monthPlanCoveredAct
			pt.IsOverspent = monthPlanCoveredAct > monthPlanSum
		}
		if pt.IsOverspent {
			summary.OverspentMonthCount++
		}

		envCopy, actCopy, carryCopy, fundsCopy := monthEnvSum, monthActSum, monthCarrySum, snap.BudgetFundsMinor
		pt.EnvelopeBudgetMinor = &envCopy
		pt.ActualMinor = &actCopy
		pt.EndingCarryoverMinor = &carryCopy
		pt.BudgetFundsMinor = &fundsCopy
		pt.UnplannedAdjustmentCount = unplannedByMonth[m]
		trend = append(trend, pt)
	}

	rows := make([]BudgetReviewCategory, 0, len(categories))
	carryoverTop := make([]BudgetCarryoverCategory, 0)
	stagnant := make([]BudgetStagnantCategory, 0)
	var totalEndingCarryover int64

	for _, c := range categories {
		agg := aggs[c.ID]
		if c.Archived && !agg.hasActivity {
			continue
		}
		row := BudgetReviewCategory{
			CategoryID:          c.ID,
			Name:                c.Name,
			Archived:            c.Archived,
			EnvelopeBudgetMinor: agg.envTotal,
			ActualMinor:         agg.actualTotal,
			PlannedMonths:       agg.plannedM,
			OverspentMonths:     agg.overspentM,
			OnTrackMonths:       agg.onTrackM,
		}
		if agg.hasPlan {
			v := agg.planTotal
			row.PlannedMinor = &v
		}

		var baseVal *int64
		var coveredAct int64
		if baseline == "envelope" {
			v := agg.envTotal
			baseVal = &v
			coveredAct = agg.actualTotal
		} else if agg.hasPlan {
			v := agg.planTotal
			baseVal = &v
			coveredAct = agg.planCovered
		}

		if baseVal != nil {
			v := *baseVal - coveredAct
			row.VarianceMinor = &v
			row.ExecutionRateBps = rateBps(coveredAct, *baseVal)
			row.IsOverspent = coveredAct > *baseVal
			if row.IsOverspent {
				summary.OverspentCategoryCount++
			}
		} else if agg.actualTotal != 0 {
			summary.UnplannedCategoryCount++
		}
		rows = append(rows, row)

		if agg.lastEnding > 0 {
			totalEndingCarryover += agg.lastEnding
			carryoverTop = append(carryoverTop, BudgetCarryoverCategory{
				CategoryID:           c.ID,
				Name:                 c.Name,
				Archived:             c.Archived,
				EndingCarryoverMinor: agg.lastEnding,
				NetUsedMinor:         agg.lastNetUsed,
			})
		}

		// 长期沉淀判定：截至 cutoffMonth 往前连续 >= 3 个月期末正结转且消耗率 < 20%
		streak := 0
		var streakUsageBpsSum int64
		for i := len(agg.monthRecords) - 1; i >= 0; i-- {
			rec := agg.monthRecords[i]
			if rec.ending <= 0 || rec.pool <= 0 {
				break
			}
			usageBps := rateBps(rec.used, rec.pool)
			if usageBps == nil || *usageBps >= 2000 {
				break
			}
			streak++
			streakUsageBpsSum += *usageBps
		}
		if streak >= 3 {
			stagnant = append(stagnant, BudgetStagnantCategory{
				CategoryID:           c.ID,
				Name:                 c.Name,
				Archived:             c.Archived,
				StagnantStreakMonths: streak,
				EndingCarryoverMinor: agg.lastEnding,
				AvgUsageRateBps:      streakUsageBpsSum / int64(streak),
			})
		}
	}

	if baseline == "plan" {
		summary.UnplannedActualMinor = summary.ActualTotalMinor - summary.BaselineCoveredActualMinor
	}
	var baseTotal int64
	if baseline == "envelope" {
		baseTotal = summary.EnvelopeTotalMinor
	} else {
		baseTotal = summary.YTDPlannedMinor
	}
	if summary.HasBaseline {
		summary.VarianceMinor = baseTotal - summary.BaselineCoveredActualMinor
		summary.ExecutionRateBps = rateBps(summary.BaselineCoveredActualMinor, baseTotal)
	}

	sortReviewCategories(rows)
	slices.SortFunc(carryoverTop, func(a, b BudgetCarryoverCategory) int {
		if o := cmp.Compare(b.EndingCarryoverMinor, a.EndingCarryoverMinor); o != 0 {
			return o
		}
		return cmp.Compare(a.CategoryID, b.CategoryID)
	})
	slices.SortFunc(stagnant, func(a, b BudgetStagnantCategory) int {
		if o := cmp.Compare(b.EndingCarryoverMinor, a.EndingCarryoverMinor); o != 0 {
			return o
		}
		return cmp.Compare(a.CategoryID, b.CategoryID)
	})

	asOfMonth := cutoff
	var funds int64
	if hasLastSnap {
		funds = lastSnap.BudgetFundsMinor
	}
	y := year
	return BudgetReview{
		Book:         book,
		Scope:        "year",
		Baseline:     baseline,
		Year:         &y,
		CutoffMonth:  cutoff,
		Summary:      summary,
		MonthlyTrend: trend,
		Categories:   rows,
		Adjustments:  buildAdjustmentsReview(activeMovements, catMeta),
		Carryover: BudgetReviewCarryover{
			AsOfMonth:                 asOfMonth,
			TotalEndingCarryoverMinor: totalEndingCarryover,
			BudgetFundsMinor:          funds,
			CarryoverShareBps:         rateBps(totalEndingCarryover, funds),
			TopCategories:             carryoverTop,
			StagnantCategories:        stagnant,
		},
	}
}
