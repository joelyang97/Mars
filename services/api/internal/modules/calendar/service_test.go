package calendar

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
)

func build(t *testing.T, year, month int, today string) MonthView {
	t.Helper()
	at, err := time.Parse(dateLayout, today)
	if err != nil {
		t.Fatalf("测试日期写错 %q: %v", today, err)
	}
	return BuildMonth(year, month, at)
}

func dayOf(t *testing.T, view MonthView, date string) Day {
	t.Helper()
	for _, d := range view.Days {
		if d.Date == date {
			return d
		}
	}
	t.Fatalf("月份视图里没有 %s", date)
	return Day{}
}

func dayByDate(t *testing.T, date string) Day {
	t.Helper()
	at := mustDate(t, date)
	return dayOf(t, BuildMonth(at.Year(), int(at.Month()), at), date)
}

func requireValidation(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("期望 400 validation_failed，实际没有报错")
	}
	e := errs.From(err)
	if e.Code != errs.CodeValidation || e.Status != http.StatusBadRequest {
		t.Fatalf("期望 validation_failed/400，实际 %s/%d", e.Code, e.Status)
	}
}

func TestGridShape(t *testing.T) {
	cases := []struct {
		year, month int
		wantStart   string
		wantInMonth int
	}{
		{2026, 2, "2026-02-01", 28},
		{2026, 1, "2025-12-28", 31},
		{2026, 4, "2026-03-29", 30},
		{2025, 12, "2025-11-30", 31},
	}
	for _, c := range cases {
		view := build(t, c.year, c.month, "2026-02-17")
		if len(view.Days) != gridDays {
			t.Fatalf("%d-%02d: 期望 %d 格，实际 %d", c.year, c.month, gridDays, len(view.Days))
		}
		if got := view.Days[0].Date; got != c.wantStart {
			t.Fatalf("%d-%02d: 起始日期望 %s，实际 %s", c.year, c.month, c.wantStart, got)
		}
		inMonth := 0
		for _, d := range view.Days {
			if d.InMonth {
				inMonth++
			}
		}
		if inMonth != c.wantInMonth {
			t.Fatalf("%d-%02d: 期望 %d 天落在本月，实际 %d", c.year, c.month, c.wantInMonth, inMonth)
		}
		for i, d := range view.Days {
			want := mustDate(t, c.wantStart).AddDate(0, 0, i).Format(dateLayout)
			if d.Date != want {
				t.Fatalf("%d-%02d: 第 %d 格期望 %s，实际 %s", c.year, c.month, i, want, d.Date)
			}
		}
	}
}

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(dateLayout, s)
	if err != nil {
		t.Fatalf("解析 %q 失败: %v", s, err)
	}
	return v
}

func TestWeekStartsOnSunday(t *testing.T) {
	for _, year := range []int{2000, 2024, 2025, 2026, 2027, 2100} {
		for month := 1; month <= 12; month++ {
			view := build(t, year, month, "2026-02-17")
			if len(view.Days) != gridDays {
				t.Fatalf("%d-%02d: 期望 %d 格，实际 %d", year, month, gridDays, len(view.Days))
			}
			if wd := mustDate(t, view.Days[0].Date).Weekday(); wd != time.Sunday {
				t.Fatalf("%d-%02d: 首格 %s 是 %v，不是周日", year, month, view.Days[0].Date, wd)
			}
			seen := make(map[string]bool, gridDays)
			for i, d := range view.Days {
				if seen[d.Date] {
					t.Fatalf("%d-%02d: %s 重复出现", year, month, d.Date)
				}
				seen[d.Date] = true
				if i > 0 && mustDate(t, d.Date).Sub(mustDate(t, view.Days[i-1].Date)) != 24*time.Hour {
					t.Fatalf("%d-%02d: %s 与前一日不连续", year, month, d.Date)
				}
			}
		}
	}
}

func TestLunarLabelPriority(t *testing.T) {
	cases := []struct {
		date, wantLabel, wantJieQi string
	}{
		{"2026-02-17", "正月", ""},
		{"2026-02-18", "雨水", "雨水"},
		{"2026-02-25", "初九", ""},
		{"2026-10-08", "寒露", "寒露"},
		{"2026-12-09", "冬月", ""},
		{"2027-01-08", "腊月", ""},
	}
	for _, c := range cases {
		d := dayByDate(t, c.date)
		if d.LunarLabel != c.wantLabel || d.JieQi != c.wantJieQi {
			t.Fatalf("%s: 期望 lunarLabel=%q jieQi=%q，实际 %q/%q",
				c.date, c.wantLabel, c.wantJieQi, d.LunarLabel, d.JieQi)
		}
	}
}

func TestHolidayMarks(t *testing.T) {
	view := build(t, 2026, 2, "2026-02-17")
	cases := []struct{ date, wantHoliday string }{
		{"2026-02-14", "workday"},
		{"2026-02-17", "holiday"},
		{"2026-02-24", ""},
	}
	for _, c := range cases {
		if got := dayOf(t, view, c.date).Holiday; got != c.wantHoliday {
			t.Fatalf("%s: 期望 holiday=%q，实际 %q", c.date, c.wantHoliday, got)
		}
	}
}

func TestHasHolidayData(t *testing.T) {
	cases := []struct {
		year int
		want bool
	}{
		{2025, true},
		{2026, true},
		{2024, false},
		{2027, false},
	}
	for _, c := range cases {
		view := build(t, c.year, 6, "2026-02-17")
		if view.HasHolidayData != c.want {
			t.Fatalf("%d: 期望 hasHolidayData=%v，实际 %v", c.year, c.want, view.HasHolidayData)
		}
	}
}

func TestIsToday(t *testing.T) {
	view := build(t, 2026, 2, "2026-03-05")
	hits := 0
	for _, d := range view.Days {
		if d.IsToday {
			hits++
			if d.Date != "2026-03-05" || d.InMonth {
				t.Fatalf("isToday 标记错误: %+v", d)
			}
		}
	}
	if hits != 1 || view.Today != "2026-03-05" {
		t.Fatalf("isToday/today 错误: hits=%d today=%s", hits, view.Today)
	}
}

func TestValidateYearMonth(t *testing.T) {
	cases := []struct {
		year, month int
		wantErr     bool
	}{
		{2000, 1, false},
		{2100, 12, false},
		{1999, 1, true},
		{2101, 1, true},
		{2026, 0, true},
		{2026, 13, true},
	}
	for _, c := range cases {
		err := validateYearMonth(c.year, c.month)
		if c.wantErr {
			requireValidation(t, err)
		} else if err != nil {
			t.Fatalf("%d-%d 不应报错: %v", c.year, c.month, err)
		}
	}
}

func TestServiceUsesShanghaiClock(t *testing.T) {
	svc := NewService()
	_, offset := svc.now().Zone()
	if offset != 8*60*60 {
		t.Fatalf("日历应固定使用 Asia/Shanghai（UTC+8），实际偏移 %d 秒", offset)
	}
}

func TestMonthResponseJSON(t *testing.T) {
	view := BuildMonth(2026, 2, mustDate(t, "2026-02-17"))
	raw, err := json.Marshal(toMonthResponse(view))
	if err != nil {
		t.Fatalf("序列化月份视图失败: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	days := got["days"].([]any)
	if len(days) != gridDays {
		t.Fatalf("days 期望 %d，实际 %d", gridDays, len(days))
	}
	first := days[0].(map[string]any)
	if _, hasEvents := first["events"]; hasEvents {
		t.Fatalf("纯万年历响应不应再包含 events 字段")
	}
}
