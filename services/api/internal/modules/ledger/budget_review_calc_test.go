package ledger

import "testing"

func TestBudgetReviewCalcMonthAndBaselines(t *testing.T) {
	p1800, p0 := int64(180000), int64(0)
	monthSnap := Budget{
		Book:             Book{Initialized: true, Currency: cny, CurrentMonth: "2026-12"},
		Month:            "2026-12",
		BudgetFundsMinor: 1000000,
		Categories: []BudgetCategory{
			{CategoryID: "food", Name: "餐饮", CarryoverMinor: 10000, NetAssignedMinor: 170000, NetUsedMinor: 192000, AvailableMinor: -12000, PlannedMinor: &p1800},
			{CategoryID: "snack", Name: "零食", CarryoverMinor: 0, NetAssignedMinor: 0, NetUsedMinor: 5000, AvailableMinor: -5000, PlannedMinor: &p0},
			{CategoryID: "other", Name: "其他", CarryoverMinor: 0, NetAssignedMinor: 30000, NetUsedMinor: 14000, AvailableMinor: 16000, PlannedMinor: nil},
		},
	}
	foodID, otherID := "food", "other"
	movements := []BudgetMovement{
		{BudgetMovementInput: BudgetMovementInput{Month: "2026-12", Kind: "allocate", AmountMinor: 170000, ToCategoryID: &foodID}},
		{BudgetMovementInput: BudgetMovementInput{Month: "2026-12", Kind: "move", AmountMinor: 10000, FromCategoryID: &otherID, ToCategoryID: &foodID}},
		{BudgetMovementInput: BudgetMovementInput{Month: "2026-12", Kind: "cover_overspending", AmountMinor: 12000, ToCategoryID: &foodID}},
	}

	rev := buildMonthlyBudgetReview(monthSnap, movements, "plan")
	if rev.Scope != "month" || rev.Baseline != "plan" {
		t.Fatalf("unexpected header: %+v", rev)
	}
	if rev.Summary.PlannedTotalMinor != 180000 || rev.Summary.ActualTotalMinor != 211000 ||
		rev.Summary.BaselineCoveredActualMinor != 197000 || rev.Summary.UnplannedActualMinor != 14000 ||
		rev.Summary.UnplannedCategoryCount != 1 || rev.Summary.OverspentCategoryCount != 2 {
		t.Fatalf("unexpected plan summary: %+v", rev.Summary)
	}
	// 197000 / 180000 = 109.444% -> 10944 bps
	if rev.Summary.ExecutionRateBps == nil || *rev.Summary.ExecutionRateBps != 10944 {
		t.Fatalf("executionRateBps = %v, want 10944", rev.Summary.ExecutionRateBps)
	}
	// adjustments
	if rev.Adjustments.UnplannedTotalCount != 2 || rev.Adjustments.UnplannedTotalAmountMinor != 22000 ||
		rev.Adjustments.Allocate.Count != 1 {
		t.Fatalf("unexpected adjustments: %+v", rev.Adjustments)
	}
	if len(rev.Adjustments.TopCategories) == 0 || rev.Adjustments.TopCategories[0].CategoryID != "food" ||
		rev.Adjustments.TopCategories[0].TotalUnplannedCount != 2 {
		t.Fatalf("unexpected top adjustment categories: %+v", rev.Adjustments.TopCategories)
	}
	// carryover: only other has positive available 16000 out of 1000000 -> 160 bps
	if rev.Carryover.TotalEndingCarryoverMinor != 16000 || rev.Carryover.CarryoverShareBps == nil || *rev.Carryover.CarryoverShareBps != 160 {
		t.Fatalf("unexpected carryover: %+v", rev.Carryover)
	}

	// envelope baseline switch
	envRev := buildMonthlyBudgetReview(monthSnap, movements, "envelope")
	if envRev.Summary.EnvelopeTotalMinor != 210000 || envRev.Summary.UnplannedCategoryCount != 0 {
		t.Fatalf("unexpected envelope summary: %+v", envRev.Summary)
	}
}

func TestBudgetReviewCalcAnnualYTDAndStagnantCarryover(t *testing.T) {
	book := Book{Initialized: true, Currency: cny, CurrentMonth: "2026-04"}
	cats := []Category{
		{ID: "travel", Name: "旅行"},
		{ID: "food", Name: "餐饮"},
	}
	// 1-4 月已进入，5-12 月为未来
	plansByMonth := make(map[string]map[string]int64)
	for _, m := range yearMonthStrings(2026) {
		plansByMonth[m] = map[string]int64{"travel": 50000, "food": 100000}
	}
	snaps := make(map[string]Budget)
	// travel 连续 4 个月结转递增且消耗率 < 20%；food 正常消费且 2 月超支
	for i, m := range []string{"2026-01", "2026-02", "2026-03", "2026-04"} {
		foodUsed := int64(90000)
		if i == 1 {
			foodUsed = 120000
		}
		snaps[m] = Budget{
			Book:             book,
			Month:            m,
			BudgetFundsMinor: 500000,
			Categories: []BudgetCategory{
				{
					CategoryID: "travel", Name: "旅行",
					CarryoverMinor:   int64(i) * 50000,
					NetAssignedMinor: 50000,
					NetUsedMinor:     2000, // < 20%
					AvailableMinor:   int64(i+1)*50000 - 2000,
				},
				{
					CategoryID: "food", Name: "餐饮",
					CarryoverMinor:   0,
					NetAssignedMinor: 100000,
					NetUsedMinor:     foodUsed,
					AvailableMinor:   100000 - foodUsed,
				},
			},
		}
	}

	rev := buildAnnualBudgetReview(annualReviewInput{
		Book: book, Year: 2026, Categories: cats, SnapsByMonth: snaps, PlansByMonth: plansByMonth, Baseline: "plan",
	})
	if rev.CutoffMonth != "2026-04" || len(rev.MonthlyTrend) != 12 {
		t.Fatalf("unexpected annual header: cutoff=%s trend=%d", rev.CutoffMonth, len(rev.MonthlyTrend))
	}
	if rev.MonthlyTrend[3].IsFuture || !rev.MonthlyTrend[4].IsFuture || rev.MonthlyTrend[4].ActualMinor != nil {
		t.Fatalf("unexpected future flags: m4=%+v m5=%+v", rev.MonthlyTrend[3], rev.MonthlyTrend[4])
	}
	// YTD planned = 4 * 150000 = 600000, Annual planned = 12 * 150000 = 1800000, Remaining = 1200000
	if rev.Summary.YTDPlannedMinor != 600000 || rev.Summary.PlannedTotalMinor != 1800000 || rev.Summary.RemainingPlannedMinor != 1200000 {
		t.Fatalf("unexpected annual plan totals: %+v", rev.Summary)
	}
	// Stagnant carryover: travel has 4 consecutive months > 0 and usage < 20%
	if len(rev.Carryover.StagnantCategories) != 1 || rev.Carryover.StagnantCategories[0].CategoryID != "travel" ||
		rev.Carryover.StagnantCategories[0].StagnantStreakMonths != 4 {
		t.Fatalf("unexpected stagnant categories: %+v", rev.Carryover.StagnantCategories)
	}
}
