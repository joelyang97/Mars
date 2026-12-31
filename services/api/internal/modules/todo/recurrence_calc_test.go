package todo

import (
	"reflect"
	"testing"
)

func TestExpandOccurrences_Solar(t *testing.T) {
	tests := []struct {
		name string
		spec ScheduleSpec
		from string
		to   string
		want []string
	}{
		{
			name: "daily every 3 days respects startDate and endDate",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceDaily, Interval: 3},
				StartDate: "2026-12-01",
				EndDate:   "2026-12-10",
			},
			from: "2026-11-28",
			to:   "2026-12-15",
			want: []string{"2026-12-01", "2026-12-04", "2026-12-07", "2026-12-10"},
		},
		{
			name: "daily respects activeFrom after resume without shifting anchor phase",
			spec: ScheduleSpec{
				Rule:       RecurrenceRule{Type: RecurrenceDaily, Interval: 3},
				StartDate:  "2026-12-01",
				ActiveFrom: "2026-12-05",
			},
			from: "2026-12-01",
			to:   "2026-12-10",
			want: []string{"2026-12-07", "2026-12-10"},
		},
		{
			name: "weekly mon and thu",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceWeekly, Weekdays: []int{1, 4}},
				StartDate: "2026-12-28", // Monday
			},
			from: "2026-12-28",
			to:   "2027-01-06",
			want: []string{"2026-12-28", "2026-12-31", "2027-01-04"},
		},
		{
			name: "monthly_day 31 clamps to month end in short months and leap feb",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceMonthlyDay, Day: 31},
				StartDate: "2027-01-01",
			},
			from: "2027-01-01",
			to:   "2027-04-30",
			want: []string{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"},
		},
		{
			name: "monthly_last_day handles 28 29 30 31",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceMonthlyLastDay},
				StartDate: "2027-12-01",
			},
			from: "2027-12-01",
			to:   "2028-04-30",
			want: []string{"2027-12-31", "2028-01-31", "2028-02-29", "2028-03-31", "2028-04-30"},
		},
		{
			name: "yearly feb 29 clamps to feb 28 in non-leap year",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceYearly, Month: 2, Day: 29},
				StartDate: "2027-01-01",
			},
			from: "2027-01-01",
			to:   "2029-12-31",
			want: []string{"2027-02-28", "2028-02-29", "2029-02-28"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExpandOccurrences(tc.spec, tc.from, tc.to)
			if err != nil {
				t.Fatalf("ExpandOccurrences returned error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExpandOccurrences_Lunar(t *testing.T) {
	tests := []struct {
		name string
		spec ScheduleSpec
		from string
		to   string
		want []string
	}{
		{
			name: "lunar_monthly_day triggers in leap month too (2025 has leap 6th month)",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceLunarMonthlyDay, Day: 1},
				StartDate: "2025-06-01",
			},
			from: "2025-06-20",
			to:   "2025-08-30",
			want: []string{"2025-06-25", "2025-07-25", "2025-08-23"},
		},
		{
			name: "lunar_yearly triggers only in regular month, skips leap month",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceLunarYearly, Month: 6, Day: 1},
				StartDate: "2025-01-01",
			},
			from: "2025-01-01",
			to:   "2025-12-31",
			want: []string{"2025-06-25"},
		},
		{
			name: "lunar_yearly_last_day handles 29-day and 30-day twelfth months (Chuxi)",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceLunarYearlyLastDay},
				StartDate: "2026-01-01",
			},
			from: "2026-01-01",
			to:   "2029-12-31",
			want: []string{"2026-02-16", "2027-02-05", "2028-01-25", "2029-02-12"},
		},
		{
			name: "lunar_monthly_day 30 clamps to 29 in small months",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceLunarMonthlyDay, Day: 30},
				StartDate: "2026-02-01",
			},
			from: "2026-02-01",
			to:   "2026-03-31",
			// 2026-02-16 is 腊月廿九 (small), 2026-03-18 is 正月三十 (large)
			want: []string{"2026-02-16", "2026-03-18"},
		},
		{
			name: "lunar_monthly_last_day matches month end across small and large months",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceLunarMonthlyLastDay},
				StartDate: "2026-02-01",
			},
			from: "2026-02-01",
			to:   "2026-03-31",
			want: []string{"2026-02-16", "2026-03-18"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExpandOccurrences(tc.spec, tc.from, tc.to)
			if err != nil {
				t.Fatalf("ExpandOccurrences returned error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNextOccurrence(t *testing.T) {
	next, ok := NextOccurrence(ScheduleSpec{
		Rule:      RecurrenceRule{Type: RecurrenceMonthlyLastDay},
		StartDate: "2026-01-01",
	}, "2026-12-31")
	if !ok || next != "2026-12-31" {
		t.Fatalf("got (%q, %v), want (2026-12-31, true)", next, ok)
	}

	nextLunar, ok := NextOccurrence(ScheduleSpec{
		Rule:      RecurrenceRule{Type: RecurrenceLunarYearlyLastDay},
		StartDate: "2026-12-31",
	}, "2026-12-31")
	if !ok || nextLunar != "2027-02-05" {
		t.Fatalf("got (%q, %v), want (2027-02-05, true)", nextLunar, ok)
	}

	_, okEnded := NextOccurrence(ScheduleSpec{
		Rule:      RecurrenceRule{Type: RecurrenceDaily, Interval: 1},
		StartDate: "2026-01-01",
		EndDate:   "2026-12-30",
	}, "2026-12-31")
	if okEnded {
		t.Fatalf("expected false after endDate")
	}
}

func TestFormatRecurrenceSummary(t *testing.T) {
	if got := FormatRecurrenceSummary(RecurrenceRule{Type: RecurrenceMonthlyLastDay}); got != "公历 · 每月最后一天" {
		t.Fatalf("got %q", got)
	}
	if got := FormatRecurrenceSummary(RecurrenceRule{Type: RecurrenceLunarYearlyLastDay}); got != "农历 · 每年腊月最后一天（除夕）" {
		t.Fatalf("got %q", got)
	}
	if got := FormatRecurrenceSummary(RecurrenceRule{Type: RecurrenceLunarMonthlyDay, Day: 1}); got != "农历 · 每月初一（含闰月）" {
		t.Fatalf("got %q", got)
	}
	if got := FormatRecurrenceSummary(RecurrenceRule{Type: RecurrenceLunarYearly, Month: 8, Day: 15}); got != "农历 · 每年八月十五" {
		t.Fatalf("got %q", got)
	}
}

func TestPreviewOccurrences(t *testing.T) {
	tests := []struct {
		name  string
		spec  ScheduleSpec
		count int
		want  []string
	}{
		{
			name: "yearly feb 29 clamps to feb 28 in non-leap years and keeps feb 29 in leap year",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceYearly, Month: 2, Day: 29},
				StartDate: "2027-01-01",
			},
			count: 4,
			want:  []string{"2027-02-28", "2028-02-29", "2029-02-28", "2030-02-28"},
		},
		{
			name: "daily starting on 2100-12-31 does not emit 2101 dates",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceDaily, Interval: 1},
				StartDate: "2100-12-31",
			},
			count: 4,
			want:  []string{"2100-12-31"},
		},
		{
			name: "daily with activeFrom preserves anchor phase",
			spec: ScheduleSpec{
				Rule:       RecurrenceRule{Type: RecurrenceDaily, Interval: 3},
				StartDate:  "2026-12-01",
				ActiveFrom: "2026-12-05",
			},
			count: 4,
			want:  []string{"2026-12-07", "2026-12-10", "2026-12-13", "2026-12-16"},
		},
		{
			name: "respects endDate when fewer than count occurrences exist",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceDaily, Interval: 3},
				StartDate: "2026-12-01",
				EndDate:   "2026-12-05",
			},
			count: 4,
			want:  []string{"2026-12-01", "2026-12-04"},
		},
		{
			name: "lunar yearly last day (Chuxi) previews exact solar dates",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceLunarYearlyLastDay},
				StartDate: "2026-01-01",
			},
			count: 4,
			want:  []string{"2026-02-16", "2027-02-05", "2028-01-25", "2029-02-12"},
		},
		{
			name: "lunar monthly day includes leap month",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceLunarMonthlyDay, Day: 1},
				StartDate: "2025-06-20",
			},
			count: 3,
			want:  []string{"2025-06-25", "2025-07-25", "2025-08-23"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PreviewOccurrences(tc.spec, tc.count)
			if err != nil {
				t.Fatalf("PreviewOccurrences returned error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPreviewOccurrences_Invalid(t *testing.T) {
	invalidCases := []struct {
		name string
		spec ScheduleSpec
	}{
		{
			name: "yearly april 31",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceYearly, Month: 4, Day: 31},
				StartDate: "2026-01-01",
			},
		},
		{
			name: "yearly feb 30",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceYearly, Month: 2, Day: 30},
				StartDate: "2026-01-01",
			},
		},
		{
			name: "endDate before startDate",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceDaily, Interval: 1},
				StartDate: "2026-12-10",
				EndDate:   "2026-12-01",
			},
		},
		{
			name: "interval exceeds 365",
			spec: ScheduleSpec{
				Rule:      RecurrenceRule{Type: RecurrenceDaily, Interval: 366},
				StartDate: "2026-01-01",
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := PreviewOccurrences(tc.spec, 4); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
