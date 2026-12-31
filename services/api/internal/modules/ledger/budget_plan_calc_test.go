package ledger

import "testing"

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

	// funding deficit (unassigned < 0) with deeply overspent target (totalIncrease == 0) must still report shortfall
	deficitBudget := Budget{
		Month:           "2026-12",
		UnassignedMinor: -5000,
		Categories: []BudgetCategory{
			{CategoryID: "food", Name: "餐饮", AvailableMinor: -50000, PlannedMinor: &p600},
		},
	}
	deficitAllocs, deficitInc, deficitSF := computeApplyPlanAllocations(deficitBudget, "top_up", nil)
	if len(deficitAllocs) != 1 || deficitInc != 10000 || deficitSF != 15000 {
		t.Fatalf("deficit case 1 = (%+v, inc=%d, sf=%d)", deficitAllocs, deficitInc, deficitSF)
	}
	p100 := int64(10000)
	zeroIncDeficit := Budget{
		Month:           "2026-12",
		UnassignedMinor: -5000,
		Categories: []BudgetCategory{
			{CategoryID: "food", Name: "餐饮", AvailableMinor: -50000, PlannedMinor: &p100},
		},
	}
	_, zeroInc, zeroSF := computeApplyPlanAllocations(zeroIncDeficit, "top_up", nil)
	if zeroInc != 0 || zeroSF != 5000 {
		t.Fatalf("deficit zero-increase case = (inc=%d, sf=%d), want (0, 5000)", zeroInc, zeroSF)
	}
}
