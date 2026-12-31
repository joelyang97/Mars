package ledger

import (
	"slices"
	"testing"
)

func TestBudgetPlanMonthWindow(t *testing.T) {
	current := "2026-12"
	if got := nextBudgetMonth(current); got != "2027-01" {
		t.Fatalf("nextBudgetMonth(%q) = %q, want 2027-01", current, got)
	}
	if got := maxBudgetPlanMonth(current); got != "2031-12" {
		t.Fatalf("maxBudgetPlanMonth(%q) = %q, want 2031-12", current, got)
	}

	for _, tc := range []struct {
		month      string
		canView    bool
		canEdit    bool
		wantLocked bool
	}{
		{month: "2026-11", canView: true, canEdit: false, wantLocked: true},
		{month: "2026-12", canView: true, canEdit: true, wantLocked: false},
		{month: "2027-01", canView: true, canEdit: true, wantLocked: false},
		{month: "2031-12", canView: true, canEdit: true, wantLocked: false},
		{month: "2032-01", canView: false, canEdit: false, wantLocked: false},
		{month: "1969-12", canView: false, canEdit: false, wantLocked: false},
		{month: "2026-13", canView: false, canEdit: false, wantLocked: false},
	} {
		viewOK := validPlanViewMonth(tc.month, current)
		editOK, locked := classifyPlanEditMonth(tc.month, current)
		if viewOK != tc.canView || editOK != tc.canEdit || locked != tc.wantLocked {
			t.Errorf("month %q: got (view=%v, edit=%v, locked=%v), want (%v, %v, %v)",
				tc.month, viewOK, editOK, locked, tc.canView, tc.canEdit, tc.wantLocked)
		}
	}
}

func TestSplitAnnualPlanAmount(t *testing.T) {
	// 10000 分（100 元）均摊到 12 个月：前 11 个月 833 分，第 12 个月 837 分
	parts := splitAnnualPlanMinor(10000, 12)
	want := []int64{833, 833, 833, 833, 833, 833, 833, 833, 833, 833, 833, 837}
	if !slices.Equal(parts, want) {
		t.Fatalf("splitAnnualPlanMinor(10000, 12) = %v, want %v", parts, want)
	}
	if got := splitAnnualPlanMinor(0, 12); len(got) != 12 || got[0] != 0 || got[11] != 0 {
		t.Fatalf("splitAnnualPlanMinor(0, 12) = %v", got)
	}
}

func TestComputeApplyPlanAllocations(t *testing.T) {
	p1800, p600, p1400, p0 := int64(180000), int64(60000), int64(140000), int64(0)
	budget := Budget{
		Month:           "2026-12",
		UnassignedMinor: 150000,
		Categories: []BudgetCategory{
			{CategoryID: "food", Name: "餐饮", CarryoverMinor: 15000, NetAssignedMinor: 165000, NetUsedMinor: 192000, AvailableMinor: -12000, PlannedMinor: &p1800},
			{CategoryID: "transport", Name: "交通", CarryoverMinor: 10000, NetAssignedMinor: 20000, NetUsedMinor: 21000, AvailableMinor: 9000, PlannedMinor: &p600},
			{CategoryID: "travel", Name: "旅行", CarryoverMinor: 60000, NetAssignedMinor: 0, NetUsedMinor: 0, AvailableMinor: 60000, PlannedMinor: &p1400},
			{CategoryID: "snack", Name: "零食", CarryoverMinor: 0, NetAssignedMinor: 0, NetUsedMinor: 0, AvailableMinor: 0, PlannedMinor: &p0},
			{CategoryID: "other", Name: "其他", CarryoverMinor: 0, NetAssignedMinor: 20000, NetUsedMinor: 14000, AvailableMinor: 6000, PlannedMinor: nil},
			{CategoryID: "old", Name: "已归档", Archived: true, CarryoverMinor: 0, NetAssignedMinor: 0, NetUsedMinor: 0, AvailableMinor: 0, PlannedMinor: &p600},
		},
	}

	// top_up: transport needs 60000-(10000+20000)=30000, travel needs 140000-(60000+0)=80000 -> total 110000 <= 150000
	topUp, totalIncrease, shortfall := computeApplyPlanAllocations(budget, "top_up", nil)
	if shortfall != 0 || totalIncrease != 110000 || len(topUp) != 2 {
		t.Fatalf("top_up = (%+v, inc=%d, shortfall=%d)", topUp, totalIncrease, shortfall)
	}
	if topUp[0].CategoryID != "transport" || topUp[0].AmountMinor != 30000 ||
		topUp[1].CategoryID != "travel" || topUp[1].AmountMinor != 80000 {
		t.Fatalf("unexpected top_up items: %+v", topUp)
	}

	// full_plan: food needs 180000-165000=15000 (available -12000 -> +3000 increase), transport 40000, travel 140000 -> total increase = 183000 > 150000 -> shortfall 33000
	full, totalIncFull, shortfallFull := computeApplyPlanAllocations(budget, "full_plan", nil)
	if len(full) != 3 || totalIncFull != 183000 || shortfallFull != 33000 {
		t.Fatalf("full_plan = (%+v, inc=%d, shortfall=%d)", full, totalIncFull, shortfallFull)
	}

	// filter to single category
	onlyTravel, incTravel, sfTravel := computeApplyPlanAllocations(budget, "full_plan", []string{"travel"})
	if len(onlyTravel) != 1 || incTravel != 140000 || sfTravel != 0 {
		t.Fatalf("filtered full_plan = (%+v, inc=%d, shortfall=%d)", onlyTravel, incTravel, sfTravel)
	}
}
