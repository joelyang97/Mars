package calendar

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	lunarcal "github.com/6tail/lunar-go/calendar"
	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
)

//go:embed holidays.json
var holidaysFS embed.FS

const (
	gridDays     = 42 // 6 周 × 7 天，恒定长度，前端不需要处理月份长度差异
	minYear      = 2000
	maxYear      = 2100
	maxTitleRune = 100
	maxNoteRune  = 500
	dateLayout   = "2006-01-02"
)

type holidayFile struct {
	Days map[string]string `json:"days"`
}

// holidayTable 是内置节假日表的一次性解析结果；超出 2025–2026 的年份
// 不在 years 里，页面降级为纯公历。
type holidayTable struct {
	days  map[string]string
	years map[int]bool
}

// holidays 只读 holidays.json 一次：它是权威数据，不参与任何写入。
var holidays = sync.OnceValue(func() holidayTable {
	t := holidayTable{days: map[string]string{}, years: map[int]bool{}}
	raw, err := holidaysFS.ReadFile("holidays.json")
	if err != nil {
		return t
	}
	var f holidayFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return t
	}
	for day, kind := range f.Days {
		t.days[day] = kind
		if len(day) >= 4 {
			if y, err := strconv.Atoi(day[:4]); err == nil {
				t.years[y] = true
			}
		}
	}
	return t
})

// EventInput 是 POST /api/calendar/events 的请求体。
type EventInput struct {
	Date  string `json:"date"`
	Title string `json:"title"`
	Note  string `json:"note"`
}

type Day struct {
	Date       string
	InMonth    bool
	IsToday    bool
	LunarLabel string
	JieQi      string
	Holiday    string
	Events     []Event
}

type MonthView struct {
	Year           int
	Month          int
	Today          string
	HasHolidayData bool
	Days           []Day
}

type Service struct {
	repo *Repo
	now  func() time.Time
}

var siteLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func NewService(repo *Repo) *Service {
	return &Service{
		repo: repo,
		now:  func() time.Time { return time.Now().In(siteLocation) },
	}
}

// Month 聚合月份视图：先取该网格区间内的日程，再做纯计算。
func (s *Service) Month(ctx context.Context, userID string, year, month int) (MonthView, error) {
	if err := validateYearMonth(year, month); err != nil {
		return MonthView{}, err
	}
	start, end := gridRange(year, month)
	rows, err := s.repo.EventsBetween(ctx, userID, start.Format(dateLayout), end.Format(dateLayout))
	if err != nil {
		return MonthView{}, errs.Internal(fmt.Errorf("查询日程: %w", err))
	}
	byDate := make(map[string][]Event, len(rows))
	for _, e := range rows {
		byDate[e.Date] = append(byDate[e.Date], e)
	}
	return BuildMonth(year, month, s.now(), byDate), nil
}

// BuildMonth 是纯计算：42 格网格 + 农历 + 节气 + 节假日，不碰数据库。
func BuildMonth(year, month int, today time.Time, events map[string][]Event) MonthView {
	table := holidays()
	start, _ := gridRange(year, month)
	todayStr := today.Format(dateLayout)

	days := make([]Day, 0, gridDays)
	for i := 0; i < gridDays; i++ {
		d := start.AddDate(0, 0, i)
		key := d.Format(dateLayout)
		lunar := lunarcal.NewSolarFromYmd(d.Year(), int(d.Month()), d.Day()).GetLunar()
		jieQi := lunar.GetJieQi()

		// 事件切片永远非 nil，前端拿到的就是 [] 而不是 null
		bound := events[key]
		if bound == nil {
			bound = []Event{}
		}
		days = append(days, Day{
			Date:       key,
			InMonth:    d.Year() == year && int(d.Month()) == month,
			IsToday:    key == todayStr,
			LunarLabel: lunarLabel(lunar, jieQi),
			JieQi:      jieQi,
			Holiday:    table.days[key],
			Events:     bound,
		})
	}

	return MonthView{
		Year:           year,
		Month:          month,
		Today:          todayStr,
		HasHolidayData: table.years[year],
		Days:           days,
	}
}

// lunarLabel 优先级：节气日 → 节气名；农历初一 → "正月""腊月"；其余 → 农历日。
func lunarLabel(lunar *lunarcal.Lunar, jieQi string) string {
	switch {
	case jieQi != "":
		return jieQi
	case lunar.GetDay() == 1:
		return lunar.GetMonthInChinese() + "月"
	default:
		return lunar.GetDayInChinese()
	}
}

// gridRange 返回从「包含本月 1 号的那一周的周日」起的 42 天首尾日期。
// time.Weekday 的 Sunday 是 0，正好就是这里要的周起点。
func gridRange(year, month int) (start, end time.Time) {
	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	start = first.AddDate(0, 0, -int(first.Weekday()))
	return start, start.AddDate(0, 0, gridDays-1)
}

func validateYearMonth(year, month int) error {
	if year < minYear || year > maxYear {
		return errs.New(errs.CodeValidation, http.StatusBadRequest, "year 必须在 2000–2100 之间")
	}
	if month < 1 || month > 12 {
		return errs.New(errs.CodeValidation, http.StatusBadRequest, "month 必须在 1–12 之间")
	}
	return nil
}

func (s *Service) CreateEvent(ctx context.Context, userID string, in EventInput) (Event, error) {
	date, err := parseDate(in.Date)
	if err != nil {
		return Event{}, err
	}
	title := strings.TrimSpace(in.Title)
	if n := utf8.RuneCountInString(title); n < 1 || n > maxTitleRune {
		return Event{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "标题长度必须在 1–100 个字符之间")
	}
	note := strings.TrimSpace(in.Note)
	if strings.ContainsRune(title, '\x00') || strings.ContainsRune(note, '\x00') {
		return Event{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "标题或备注含无效字符")
	}
	if utf8.RuneCountInString(note) > maxNoteRune {
		return Event{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "备注不能超过 500 个字符")
	}

	// 主键由 Go 生成，不依赖 PG 的 gen_random_uuid()
	e := Event{ID: uuid.NewString(), Date: date, Title: title, Note: note}
	if err := s.repo.CreateEvent(ctx, e, userID); err != nil {
		return Event{}, errs.Internal(fmt.Errorf("写入日程: %w", err))
	}
	return e, nil
}

func (s *Service) DeleteEvent(ctx context.Context, userID, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return errs.New(errs.CodeNotFound, http.StatusNotFound, "日程不存在")
	}
	if err := s.repo.DeleteEvent(ctx, userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return errs.New(errs.CodeNotFound, http.StatusNotFound, "日程不存在")
		}
		return errs.Internal(fmt.Errorf("删除日程: %w", err))
	}
	return nil
}

func parseDate(raw string) (string, error) {
	t, err := time.Parse(dateLayout, raw)
	if err != nil {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "date 必须是 YYYY-MM-DD")
	}
	if err := validateYearMonth(t.Year(), int(t.Month())); err != nil {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "日期必须在 2000-01-01 到 2100-12-31 之间")
	}
	return t.Format(dateLayout), nil
}
