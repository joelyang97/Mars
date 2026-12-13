package calendar

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
)

func build(t *testing.T, year, month int, today string, events map[string][]Event) MonthView {
	t.Helper()
	at, err := time.Parse(dateLayout, today)
	if err != nil {
		t.Fatalf("测试日期写错 %q: %v", today, err)
	}
	return BuildMonth(year, month, at, events)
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

// dayByDate 用该日期所属月份构视图，避免测试自己拼月份。
func dayByDate(t *testing.T, date string) Day {
	t.Helper()
	at := mustDate(t, date)
	return dayOf(t, BuildMonth(at.Year(), int(at.Month()), at, nil), date)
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

// 42 格网格：长度恒定，起点是「包含本月 1 号的那一周的周日」，跨月部分 inMonth=false。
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
		view := build(t, c.year, c.month, "2026-02-17", nil)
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
		// 跨月填充必须连续且真实存在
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

// 周首必须是周日，且 42 天连续不重复。
func TestWeekStartsOnSunday(t *testing.T) {
	for _, year := range []int{2000, 2024, 2025, 2026, 2027, 2100} {
		for month := 1; month <= 12; month++ {
			view := build(t, year, month, "2026-02-17", nil)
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

// 农历标签优先级：节气日 > 农历初一（带月名）> 普通农历日。
func TestLunarLabelPriority(t *testing.T) {
	cases := []struct {
		date, wantLabel, wantJieQi string
	}{
		{"2026-02-17", "正月", ""},   // 春节：正月初一
		{"2026-02-18", "雨水", "雨水"}, // 节气日：标签让位给节气名
		{"2026-02-25", "初九", ""},   // 普通农历日
		{"2026-10-08", "寒露", "寒露"},
		{"2026-12-09", "冬月", ""}, // 农历十一月
		{"2027-01-08", "腊月", ""}, // 农历十二月
	}
	for _, c := range cases {
		d := dayByDate(t, c.date)
		if d.LunarLabel != c.wantLabel || d.JieQi != c.wantJieQi {
			t.Fatalf("%s: 期望 lunarLabel=%q jieQi=%q，实际 %q/%q",
				c.date, c.wantLabel, c.wantJieQi, d.LunarLabel, d.JieQi)
		}
	}
}

// 节假日与调休补班标记来自内置 holidays.json。
func TestHolidayMarks(t *testing.T) {
	view := build(t, 2026, 2, "2026-02-17", nil)
	cases := []struct{ date, wantHoliday string }{
		{"2026-02-14", "workday"}, // 春节前调休补班
		{"2026-02-17", "holiday"}, // 春节
		{"2026-02-24", ""},        // 普通工作日
	}
	for _, c := range cases {
		if got := dayOf(t, view, c.date).Holiday; got != c.wantHoliday {
			t.Fatalf("%s: 期望 holiday=%q，实际 %q", c.date, c.wantHoliday, got)
		}
	}

	jan := build(t, 2025, 1, "2026-02-17", nil)
	if got := dayOf(t, jan, "2025-01-26").Holiday; got != "workday" {
		t.Fatalf("2025-01-26: 期望 workday，实际 %q", got)
	}
}

// 内置数据只覆盖 2025–2026；超出范围降级为纯公历，不报错。
func TestHasHolidayData(t *testing.T) {
	cases := []struct {
		year int
		want bool
	}{
		{2025, true},
		{2026, true},
		{2024, false},
		{2027, false},
		{2030, false},
		{2100, false},
	}
	for _, c := range cases {
		view := build(t, c.year, 6, "2026-02-17", nil)
		if view.HasHolidayData != c.want {
			t.Fatalf("%d: 期望 hasHolidayData=%v，实际 %v", c.year, c.want, view.HasHolidayData)
		}
		if len(view.Days) != gridDays {
			t.Fatalf("%d: 降级后仍应有 %d 格，实际 %d", c.year, gridDays, len(view.Days))
		}
	}
}

// today 标记与 42 格内的日期绑定，跨月视图也不会标错。
func TestIsToday(t *testing.T) {
	view := build(t, 2026, 2, "2026-03-05", nil)
	hits := 0
	for _, d := range view.Days {
		if d.IsToday {
			hits++
			if d.Date != "2026-03-05" {
				t.Fatalf("isToday 标到了 %s", d.Date)
			}
			if d.InMonth {
				t.Fatalf("2026-03-05 不应属于 2026 年 2 月")
			}
		}
	}
	if hits != 1 {
		t.Fatalf("期望恰好 1 个 isToday，实际 %d", hits)
	}
	if view.Today != "2026-03-05" {
		t.Fatalf("today 期望 2026-03-05，实际 %s", view.Today)
	}
}

// 事件按日期挂到格子上；没有事件的格子必须是空切片而不是 nil（JSON 里是 []）。
func TestBuildMonthAttachesEvents(t *testing.T) {
	events := map[string][]Event{
		"2026-02-17": {
			{ID: "a", Date: "2026-02-17", Title: "体检", Note: ""},
			{ID: "b", Date: "2026-02-17", Title: "买年货", Note: "带福字"},
		},
	}
	view := build(t, 2026, 2, "2026-02-17", events)
	hit := dayOf(t, view, "2026-02-17")
	if len(hit.Events) != 2 || hit.Events[0].Title != "体检" || hit.Events[1].Note != "带福字" {
		t.Fatalf("2026-02-17 的事件挂载不对: %+v", hit.Events)
	}
	empty := dayOf(t, view, "2026-02-16")
	if empty.Events == nil || len(empty.Events) != 0 {
		t.Fatalf("无事件格子应为空切片，实际 %#v", empty.Events)
	}
}

func TestValidateYearMonth(t *testing.T) {
	cases := []struct {
		year, month int
		wantErr     bool
	}{
		{2000, 1, false},
		{2100, 12, false},
		{2026, 2, false},
		{1999, 1, true},
		{2101, 1, true},
		{2026, 0, true},
		{2026, 13, true},
		{0, 0, true},
	}
	for _, c := range cases {
		err := validateYearMonth(c.year, c.month)
		if c.wantErr {
			requireValidation(t, err)
			continue
		}
		if err != nil {
			t.Fatalf("%d-%d 不应报错: %v", c.year, c.month, err)
		}
	}
}

// 校验失败一律在碰 repo 之前返回，所以这里用零值 Service 就够。
func TestCreateEventValidation(t *testing.T) {
	svc := &Service{}
	longTitle := ""
	for i := 0; i < 101; i++ {
		longTitle += "体"
	}
	longNote := ""
	for i := 0; i < 501; i++ {
		longNote += "注"
	}
	cases := []struct {
		name string
		in   EventInput
	}{
		{"日期不可解析", EventInput{Date: "2026-2-1", Title: "体检"}},
		{"日期不存在", EventInput{Date: "2026-02-30", Title: "体检"}},
		{"日期为空", EventInput{Date: "", Title: "体检"}},
		{"日期早于范围", EventInput{Date: "1999-12-31", Title: "体检"}},
		{"日期晚于范围", EventInput{Date: "2101-01-01", Title: "体检"}},
		{"标题为空", EventInput{Date: "2026-02-17", Title: ""}},
		{"标题只有空白", EventInput{Date: "2026-02-17", Title: "   "}},
		{"标题超长", EventInput{Date: "2026-02-17", Title: longTitle}},
		{"备注超长", EventInput{Date: "2026-02-17", Title: "体检", Note: longNote}},
		{"标题含 NUL", EventInput{Date: "2026-02-17", Title: "体\x00检"}},
		{"备注含 NUL", EventInput{Date: "2026-02-17", Title: "体检", Note: "备\x00注"}},
	}
	for _, c := range cases {
		if _, err := svc.CreateEvent(t.Context(), "user", c.in); err == nil {
			t.Fatalf("%s: 期望校验失败，实际通过", c.name)
		} else {
			requireValidation(t, err)
		}
	}
}

func TestParseDate(t *testing.T) {
	if got, err := parseDate("2026-02-17"); err != nil || got != "2026-02-17" {
		t.Fatalf("期望 2026-02-17，实际 %q/%v", got, err)
	}
	for _, bad := range []string{
		"2026-02-30", "2026/02/17", "2026-13-01", "2026-02-17T00:00:00Z",
		"1999-12-31", "2101-01-01",
	} {
		if _, err := parseDate(bad); err == nil {
			t.Fatalf("%q 应被拒绝", bad)
		}
	}
}

func TestServiceUsesShanghaiClock(t *testing.T) {
	svc := NewService(nil)
	_, offset := svc.now().Zone()
	if offset != 8*60*60 {
		t.Fatalf("日历应固定使用 Asia/Shanghai（UTC+8），实际偏移 %d 秒", offset)
	}
}

// 非法 uuid 不该打到数据库，直接按不存在处理。

// 冻结契约的 JSON 形状：camelCase、days 恒 42、无事件时 events 是 []。
func TestMonthResponseJSON(t *testing.T) {
	view := BuildMonth(2026, 2, mustDate(t, "2026-02-17"), map[string][]Event{
		"2026-02-17": {{ID: "id-1", Date: "2026-02-17", Title: "体检", Note: ""}},
	})
	raw, err := json.Marshal(toMonthResponse(view))
	if err != nil {
		t.Fatalf("序列化月份视图失败: %v", err)
	}

	var got struct {
		Year           int    `json:"year"`
		Month          int    `json:"month"`
		Today          string `json:"today"`
		HasHolidayData bool   `json:"hasHolidayData"`
		Days           []struct {
			Date       string `json:"date"`
			InMonth    bool   `json:"inMonth"`
			IsToday    bool   `json:"isToday"`
			LunarLabel string `json:"lunarLabel"`
			JieQi      string `json:"jieQi"`
			Holiday    string `json:"holiday"`
			Events     []struct {
				ID    string `json:"id"`
				Date  string `json:"date"`
				Title string `json:"title"`
				Note  string `json:"note"`
			} `json:"events"`
		} `json:"days"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("反序列化月份视图失败: %v", err)
	}
	if got.Year != 2026 || got.Month != 2 || got.Today != "2026-02-17" || !got.HasHolidayData {
		t.Fatalf("顶层字段不对: %+v", got)
	}
	if len(got.Days) != gridDays {
		t.Fatalf("days 期望 %d 条，实际 %d", gridDays, len(got.Days))
	}
	if got.Days[0].Date != "2026-02-01" {
		t.Fatalf("首格期望 2026-02-01，实际 %s", got.Days[0].Date)
	}

	var target *struct{ Date, LunarLabel, JieQi, Holiday string }
	for i := range got.Days {
		if got.Days[i].Date == "2026-02-17" {
			target = &struct{ Date, LunarLabel, JieQi, Holiday string }{
				got.Days[i].Date, got.Days[i].LunarLabel, got.Days[i].JieQi, got.Days[i].Holiday}
			if !got.Days[i].IsToday || !got.Days[i].InMonth {
				t.Fatalf("2026-02-17 应是本月且是今天: %+v", got.Days[i])
			}
			if len(got.Days[i].Events) != 1 || got.Days[i].Events[0].ID != "id-1" || got.Days[i].Events[0].Title != "体检" {
				t.Fatalf("2026-02-17 的事件不对: %+v", got.Days[i].Events)
			}
		}
	}
	if target == nil {
		t.Fatal("days 里没有 2026-02-17")
	}
	if target.LunarLabel != "正月" || target.JieQi != "" || target.Holiday != "holiday" {
		t.Fatalf("2026-02-17 农历/节气/节假日不对: %+v", target)
	}

	for _, d := range got.Days {
		if d.Date == "2026-02-16" && d.Events == nil {
			t.Fatal("无事件格子的 events 必须是 []，不是 null")
		}
	}
}

func TestDeleteEventRejectsBadID(t *testing.T) {
	svc := &Service{}
	err := svc.DeleteEvent(t.Context(), "user", "not-a-uuid")
	if err == nil {
		t.Fatal("期望 404 not_found，实际没有报错")
	}
	e := errs.From(err)
	if e.Code != errs.CodeNotFound || e.Status != http.StatusNotFound {
		t.Fatalf("期望 not_found/404，实际 %s/%d", e.Code, e.Status)
	}
}
