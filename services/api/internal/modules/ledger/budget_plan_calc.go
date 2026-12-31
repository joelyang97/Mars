package ledger

import (
	"fmt"
	"time"
)

const (
	minPlanYear      = 1970
	maxPlanAheadYear = 5
)

type ApplyPlanAllocation struct {
	CategoryID  string
	AmountMinor int64
}

func parseBudgetMonthTime(month string) (time.Time, bool) {
	if len(month) != 7 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01", month)
	if err != nil || t.Format("2006-01") != month {
		return time.Time{}, false
	}
	return t, true
}

func addBudgetMonths(month string, delta int) string {
	t, ok := parseBudgetMonthTime(month)
	if !ok {
		return month
	}
	return t.AddDate(0, delta, 0).Format("2006-01")
}

func nextBudgetMonth(currentMonth string) string {
	return addBudgetMonths(currentMonth, 1)
}

func maxBudgetPlanMonth(currentMonth string) string {
	return addBudgetMonths(currentMonth, maxPlanAheadYear*12)
}

func validPlanViewMonth(month, currentMonth string) bool {
	t, ok := parseBudgetMonthTime(month)
	if !ok || t.Year() < minPlanYear {
		return false
	}
	return month <= maxBudgetPlanMonth(currentMonth)
}

// classifyPlanEditMonth returns (canEdit, isLockedHistory).
// Invalid or out-of-range future months return (false, false).
func classifyPlanEditMonth(month, currentMonth string) (bool, bool) {
	if !validPlanViewMonth(month, currentMonth) {
		return false, false
	}
	if month < currentMonth {
		return false, true
	}
	return true, false
}

func validPlanYear(year int, currentMonth string) bool {
	t, ok := parseBudgetMonthTime(currentMonth)
	if !ok {
		return false
	}
	return year >= minPlanYear && year <= t.Year()+maxPlanAheadYear
}

func yearMonthStrings(year int) []string {
	months := make([]string, 12)
	for i := 0; i < 12; i++ {
		months[i] = fmt.Sprintf("%04d-%02d", year, i+1)
	}
	return months
}

func splitAnnualPlanMinor(annualMinor int64, count int) []int64 {
	if count <= 0 {
		return nil
	}
	if annualMinor < 0 {
		annualMinor = 0
	}
	base := annualMinor / int64(count)
	rem := annualMinor % int64(count)
	parts := make([]int64, count)
	for i := range parts {
		parts[i] = base
	}
	parts[count-1] += rem
	return parts
}

func computeApplyPlanAllocations(budget Budget, mode string, filterIDs []string) ([]ApplyPlanAllocation, int64, int64) {
	filter := make(map[string]bool, len(filterIDs))
	for _, id := range filterIDs {
		filter[id] = true
	}
	var allocations []ApplyPlanAllocation
	var totalIncrease int64
	for _, c := range budget.Categories {
		if c.Archived || c.PlannedMinor == nil {
			continue
		}
		if len(filter) > 0 && !filter[c.CategoryID] {
			continue
		}
		planned := *c.PlannedMinor
		var need int64
		if mode == "full_plan" {
			need = planned - c.NetAssignedMinor
		} else {
			need = planned - (c.CarryoverMinor + c.NetAssignedMinor)
		}
		if need <= 0 {
			continue
		}
		increase := max(0, c.AvailableMinor+need) - max(0, c.AvailableMinor)
		totalIncrease += increase
		allocations = append(allocations, ApplyPlanAllocation{
			CategoryID:  c.CategoryID,
			AmountMinor: need,
		})
	}
	var shortfall int64
	if totalIncrease > 0 && budget.UnassignedMinor < totalIncrease {
		shortfall = totalIncrease - max(0, budget.UnassignedMinor)
	}
	return allocations, totalIncrease, shortfall
}
