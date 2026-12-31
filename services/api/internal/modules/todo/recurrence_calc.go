package todo

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	lunarcal "github.com/6tail/lunar-go/calendar"
)

const (
	dateLayout = "2006-01-02"
	minYear    = 2000
	maxYear    = 2100
)

type RecurrenceType string

const (
	RecurrenceDaily               RecurrenceType = "daily"
	RecurrenceWeekly              RecurrenceType = "weekly"
	RecurrenceMonthlyDay          RecurrenceType = "monthly_day"
	RecurrenceMonthlyLastDay      RecurrenceType = "monthly_last_day"
	RecurrenceYearly              RecurrenceType = "yearly"
	RecurrenceLunarMonthlyDay     RecurrenceType = "lunar_monthly_day"
	RecurrenceLunarMonthlyLastDay RecurrenceType = "lunar_monthly_last_day"
	RecurrenceLunarYearly         RecurrenceType = "lunar_yearly"
	RecurrenceLunarYearlyLastDay  RecurrenceType = "lunar_yearly_last_day"
)

type RecurrenceRule struct {
	Type     RecurrenceType
	Interval int
	Weekdays []int
	Month    int
	Day      int
}

type ScheduleSpec struct {
	Rule       RecurrenceRule
	StartDate  string
	ActiveFrom string
	EndDate    string
}

func parseDateUTC(raw string) (time.Time, error) {
	t, err := time.Parse(dateLayout, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("日期必须是 YYYY-MM-DD: %w", err)
	}
	if t.Year() < minYear || t.Year() > maxYear {
		return time.Time{}, fmt.Errorf("日期必须在 %d-01-01 到 %d-12-31 之间", minYear, maxYear)
	}
	return t.UTC(), nil
}

func daysInSolarMonth(year, month int) int {
	return time.Date(year, time.Month(month+1), 0, 0, 0, 0, 0, time.UTC).Day()
}

func ValidateRecurrence(rule RecurrenceRule) (RecurrenceRule, error) {
	out := RecurrenceRule{Type: rule.Type}
	switch rule.Type {
	case RecurrenceDaily:
		interval := rule.Interval
		if interval == 0 {
			interval = 1
		}
		if interval < 1 || interval > 365 {
			return RecurrenceRule{}, errors.New("daily 间隔必须在 1–365 之间")
		}
		out.Interval = interval
	case RecurrenceWeekly:
		if len(rule.Weekdays) == 0 {
			return RecurrenceRule{}, errors.New("weekly 至少选择一个星期")
		}
		seen := make(map[int]bool, len(rule.Weekdays))
		days := make([]int, 0, len(rule.Weekdays))
		for _, w := range rule.Weekdays {
			if w < 0 || w > 6 {
				return RecurrenceRule{}, errors.New("星期必须在 0–6 之间")
			}
			if !seen[w] {
				seen[w] = true
				days = append(days, w)
			}
		}
		sort.Ints(days)
		out.Weekdays = days
	case RecurrenceMonthlyDay:
		if rule.Day < 1 || rule.Day > 31 {
			return RecurrenceRule{}, errors.New("每月第 N 天必须在 1–31 之间")
		}
		out.Day = rule.Day
	case RecurrenceMonthlyLastDay:
		// 无额外参数
	case RecurrenceYearly:
		if rule.Month < 1 || rule.Month > 12 {
			return RecurrenceRule{}, errors.New("月份必须在 1–12 之间")
		}
		maxDay := daysInSolarMonth(2024, rule.Month) // 闰年最大天数
		if rule.Day < 1 || rule.Day > maxDay {
			return RecurrenceRule{}, fmt.Errorf("%d 月的日期必须在 1–%d 之间", rule.Month, maxDay)
		}
		out.Month = rule.Month
		out.Day = rule.Day
	case RecurrenceLunarMonthlyDay:
		if rule.Day < 1 || rule.Day > 30 {
			return RecurrenceRule{}, errors.New("农历日必须在 1–30 之间")
		}
		out.Day = rule.Day
	case RecurrenceLunarMonthlyLastDay:
		// 无额外参数
	case RecurrenceLunarYearly:
		if rule.Month < 1 || rule.Month > 12 {
			return RecurrenceRule{}, errors.New("农历月份必须在 1–12 之间")
		}
		if rule.Day < 1 || rule.Day > 30 {
			return RecurrenceRule{}, errors.New("农历日必须在 1–30 之间")
		}
		out.Month = rule.Month
		out.Day = rule.Day
	case RecurrenceLunarYearlyLastDay:
		// 无额外参数
	default:
		return RecurrenceRule{}, fmt.Errorf("不支持的周期类型: %s", rule.Type)
	}
	return out, nil
}

func ExpandOccurrences(spec ScheduleSpec, fromDate, toDate string) ([]string, error) {
	rule, err := ValidateRecurrence(spec.Rule)
	if err != nil {
		return nil, err
	}
	start, err := parseDateUTC(spec.StartDate)
	if err != nil {
		return nil, fmt.Errorf("startDate 无效: %w", err)
	}
	lower := start
	if spec.ActiveFrom != "" {
		af, err := parseDateUTC(spec.ActiveFrom)
		if err != nil {
			return nil, fmt.Errorf("activeFrom 无效: %w", err)
		}
		if af.After(lower) {
			lower = af
		}
	}
	from, err := parseDateUTC(fromDate)
	if err != nil {
		return nil, fmt.Errorf("from 无效: %w", err)
	}
	to, err := parseDateUTC(toDate)
	if err != nil {
		return nil, fmt.Errorf("to 无效: %w", err)
	}
	if from.After(to) {
		return []string{}, nil
	}
	if from.After(lower) {
		lower = from
	}
	upper := to
	if spec.EndDate != "" {
		ed, err := parseDateUTC(spec.EndDate)
		if err != nil {
			return nil, fmt.Errorf("endDate 无效: %w", err)
		}
		if ed.Before(start) {
			return nil, errors.New("endDate 不能早于 startDate")
		}
		if ed.Before(upper) {
			upper = ed
		}
	}
	if lower.After(upper) {
		return []string{}, nil
	}

	switch rule.Type {
	case RecurrenceDaily:
		return expandDaily(start, lower, upper, rule.Interval), nil
	case RecurrenceWeekly:
		return expandWeekly(lower, upper, rule.Weekdays), nil
	case RecurrenceMonthlyDay:
		return expandMonthlyDay(lower, upper, rule.Day), nil
	case RecurrenceMonthlyLastDay:
		return expandMonthlyLastDay(lower, upper), nil
	case RecurrenceYearly:
		return expandYearly(lower, upper, rule.Month, rule.Day), nil
	case RecurrenceLunarMonthlyDay:
		return expandLunarMonthly(lower, upper, rule.Day, false), nil
	case RecurrenceLunarMonthlyLastDay:
		return expandLunarMonthly(lower, upper, 30, true), nil
	case RecurrenceLunarYearly:
		return expandLunarYearly(lower, upper, rule.Month, rule.Day, false), nil
	case RecurrenceLunarYearlyLastDay:
		return expandLunarYearly(lower, upper, 12, 30, true), nil
	default:
		return nil, fmt.Errorf("不支持的周期类型: %s", rule.Type)
	}
}

func NextOccurrence(spec ScheduleSpec, onOrAfter string) (string, bool) {
	if _, err := ValidateRecurrence(spec.Rule); err != nil {
		return "", false
	}
	from, err := parseDateUTC(onOrAfter)
	if err != nil {
		return "", false
	}
	start, err := parseDateUTC(spec.StartDate)
	if err != nil {
		return "", false
	}
	if start.After(from) {
		from = start
	}
	if spec.ActiveFrom != "" {
		af, err := parseDateUTC(spec.ActiveFrom)
		if err != nil {
			return "", false
		}
		if af.After(from) {
			from = af
		}
	}
	maxLimit := time.Date(maxYear, 12, 31, 0, 0, 0, 0, time.UTC)
	if spec.EndDate != "" {
		ed, err := parseDateUTC(spec.EndDate)
		if err != nil {
			return "", false
		}
		if ed.Before(maxLimit) {
			maxLimit = ed
		}
	}
	if from.After(maxLimit) {
		return "", false
	}
	// 所有支持的公历/农历周期最长间隔不超过 400 天；按 420 天窗口最多扫两轮即可命中。
	winStart := from
	for !winStart.After(maxLimit) {
		winEnd := winStart.AddDate(0, 0, 420)
		if winEnd.After(maxLimit) {
			winEnd = maxLimit
		}
		dates, err := ExpandOccurrences(spec, winStart.Format(dateLayout), winEnd.Format(dateLayout))
		if err != nil {
			return "", false
		}
		if len(dates) > 0 {
			return dates[0], true
		}
		winStart = winEnd.AddDate(0, 0, 1)
	}
	return "", false
}

func PreviewOccurrences(spec ScheduleSpec, count int) ([]string, error) {
	if _, err := ValidateRecurrence(spec.Rule); err != nil {
		return nil, err
	}
	start, err := parseDateUTC(spec.StartDate)
	if err != nil {
		return nil, fmt.Errorf("startDate 无效: %w", err)
	}
	lower := start
	if spec.ActiveFrom != "" {
		af, err := parseDateUTC(spec.ActiveFrom)
		if err != nil {
			return nil, fmt.Errorf("activeFrom 无效: %w", err)
		}
		if af.After(lower) {
			lower = af
		}
	}
	maxLimit := time.Date(maxYear, 12, 31, 0, 0, 0, 0, time.UTC)
	if spec.EndDate != "" {
		ed, err := parseDateUTC(spec.EndDate)
		if err != nil {
			return nil, fmt.Errorf("endDate 无效: %w", err)
		}
		if ed.Before(start) {
			return nil, errors.New("endDate 不能早于 startDate")
		}
		if ed.Before(maxLimit) {
			maxLimit = ed
		}
	}
	if count <= 0 || lower.After(maxLimit) {
		return []string{}, nil
	}

	out := make([]string, 0, count)
	winStart := lower
	for !winStart.After(maxLimit) && len(out) < count {
		winEnd := winStart.AddDate(0, 0, 420)
		if winEnd.After(maxLimit) {
			winEnd = maxLimit
		}
		dates, err := ExpandOccurrences(spec, winStart.Format(dateLayout), winEnd.Format(dateLayout))
		if err != nil {
			return nil, err
		}
		for _, d := range dates {
			out = append(out, d)
			if len(out) >= count {
				break
			}
		}
		winStart = winEnd.AddDate(0, 0, 1)
	}
	return out, nil
}

func expandDaily(anchor, lower, upper time.Time, interval int) []string {
	diffDays := int(lower.Sub(anchor).Hours() / 24)
	rem := diffDays % interval
	first := lower
	if rem > 0 {
		first = lower.AddDate(0, 0, interval-rem)
	}
	out := make([]string, 0)
	for cur := first; !cur.After(upper); cur = cur.AddDate(0, 0, interval) {
		out = append(out, cur.Format(dateLayout))
	}
	return out
}

func expandWeekly(lower, upper time.Time, weekdays []int) []string {
	allowed := [7]bool{}
	for _, w := range weekdays {
		allowed[w] = true
	}
	out := make([]string, 0)
	for cur := lower; !cur.After(upper); cur = cur.AddDate(0, 0, 1) {
		if allowed[int(cur.Weekday())] {
			out = append(out, cur.Format(dateLayout))
		}
	}
	return out
}

func expandMonthlyDay(lower, upper time.Time, targetDay int) []string {
	out := make([]string, 0)
	y, m := lower.Year(), int(lower.Month())
	endY, endM := upper.Year(), int(upper.Month())
	for y < endY || (y == endY && m <= endM) {
		d := targetDay
		maxD := daysInSolarMonth(y, m)
		if d > maxD {
			d = maxD
		}
		cand := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if !cand.Before(lower) && !cand.After(upper) {
			out = append(out, cand.Format(dateLayout))
		}
		m++
		if m > 12 {
			m = 1
			y++
		}
	}
	return out
}

func expandMonthlyLastDay(lower, upper time.Time) []string {
	out := make([]string, 0)
	y, m := lower.Year(), int(lower.Month())
	endY, endM := upper.Year(), int(upper.Month())
	for y < endY || (y == endY && m <= endM) {
		d := daysInSolarMonth(y, m)
		cand := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if !cand.Before(lower) && !cand.After(upper) {
			out = append(out, cand.Format(dateLayout))
		}
		m++
		if m > 12 {
			m = 1
			y++
		}
	}
	return out
}

func expandYearly(lower, upper time.Time, targetMonth, targetDay int) []string {
	out := make([]string, 0)
	for y := lower.Year(); y <= upper.Year(); y++ {
		d := targetDay
		maxD := daysInSolarMonth(y, targetMonth)
		if d > maxD {
			d = maxD
		}
		cand := time.Date(y, time.Month(targetMonth), d, 0, 0, 0, 0, time.UTC)
		if !cand.Before(lower) && !cand.After(upper) {
			out = append(out, cand.Format(dateLayout))
		}
	}
	return out
}

func expandLunarMonthly(lower, upper time.Time, targetDay int, lastDay bool) []string {
	out := make([]string, 0)
	seen := make(map[string]bool)
	for ly := lower.Year() - 1; ly <= upper.Year(); ly++ {
		months := lunarcal.NewLunarYear(ly).GetMonthsInYear()
		for e := months.Front(); e != nil; e = e.Next() {
			lm, ok := e.Value.(*lunarcal.LunarMonth)
			if !ok {
				continue
			}
			dayCount := lm.GetDayCount()
			d := targetDay
			if lastDay || d > dayCount {
				d = dayCount
			}
			solar := lunarcal.NewLunarFromYmd(ly, lm.GetMonth(), d).GetSolar()
			cand := time.Date(solar.GetYear(), time.Month(solar.GetMonth()), solar.GetDay(), 0, 0, 0, 0, time.UTC)
			if cand.Before(lower) || cand.After(upper) {
				continue
			}
			key := cand.Format(dateLayout)
			if !seen[key] {
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	sort.Strings(out)
	return out
}

func expandLunarYearly(lower, upper time.Time, targetMonth, targetDay int, lastDay bool) []string {
	out := make([]string, 0)
	seen := make(map[string]bool)
	for ly := lower.Year() - 1; ly <= upper.Year(); ly++ {
		months := lunarcal.NewLunarYear(ly).GetMonthsInYear()
		for e := months.Front(); e != nil; e = e.Next() {
			lm, ok := e.Value.(*lunarcal.LunarMonth)
			if !ok || lm.GetMonth() != targetMonth {
				continue
			}
			dayCount := lm.GetDayCount()
			d := targetDay
			if lastDay || d > dayCount {
				d = dayCount
			}
			solar := lunarcal.NewLunarFromYmd(ly, targetMonth, d).GetSolar()
			cand := time.Date(solar.GetYear(), time.Month(solar.GetMonth()), solar.GetDay(), 0, 0, 0, 0, time.UTC)
			if cand.Before(lower) || cand.After(upper) {
				continue
			}
			key := cand.Format(dateLayout)
			if !seen[key] {
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	sort.Strings(out)
	return out
}

var lunarMonthNames = [13]string{
	"", "正", "二", "三", "四", "五", "六", "七", "八", "九", "十", "冬", "腊",
}

var lunarDayNames = [31]string{
	"", "初一", "初二", "初三", "初四", "初五", "初六", "初七", "初八", "初九", "初十",
	"十一", "十二", "十三", "十四", "十五", "十六", "十七", "十八", "十九", "二十",
	"廿一", "廿二", "廿三", "廿四", "廿五", "廿六", "廿七", "廿八", "廿九", "三十",
}

func FormatRecurrenceSummary(rule RecurrenceRule) string {
	switch rule.Type {
	case RecurrenceDaily:
		if rule.Interval <= 1 {
			return "公历 · 每天"
		}
		return fmt.Sprintf("公历 · 每 %d 天", rule.Interval)
	case RecurrenceWeekly:
		names := [7]string{"日", "一", "二", "三", "四", "五", "六"}
		parts := make([]string, 0, len(rule.Weekdays))
		for _, w := range rule.Weekdays {
			if w >= 0 && w <= 6 {
				parts = append(parts, names[w])
			}
		}
		return "公历 · 每周" + strings.Join(parts, "、")
	case RecurrenceMonthlyDay:
		return fmt.Sprintf("公历 · 每月 %d 日", rule.Day)
	case RecurrenceMonthlyLastDay:
		return "公历 · 每月最后一天"
	case RecurrenceYearly:
		return fmt.Sprintf("公历 · 每年 %d 月 %d 日", rule.Month, rule.Day)
	case RecurrenceLunarMonthlyDay:
		dayName := fmt.Sprintf("%d日", rule.Day)
		if rule.Day >= 1 && rule.Day <= 30 {
			dayName = lunarDayNames[rule.Day]
		}
		return fmt.Sprintf("农历 · 每月%s（含闰月）", dayName)
	case RecurrenceLunarMonthlyLastDay:
		return "农历 · 每月最后一天（含闰月）"
	case RecurrenceLunarYearly:
		mName := fmt.Sprintf("%d", rule.Month)
		if rule.Month >= 1 && rule.Month <= 12 {
			mName = lunarMonthNames[rule.Month]
		}
		dName := fmt.Sprintf("%d日", rule.Day)
		if rule.Day >= 1 && rule.Day <= 30 {
			dName = lunarDayNames[rule.Day]
		}
		return fmt.Sprintf("农历 · 每年%s月%s", mName, dName)
	case RecurrenceLunarYearlyLastDay:
		return "农历 · 每年腊月最后一天（除夕）"
	default:
		return string(rule.Type)
	}
}
