package calendar

import (
	"embed"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	lunarcal "github.com/6tail/lunar-go/calendar"

	"github.com/joelabx/mars/services/api/internal/errs"
)

//go:embed holidays.json
var holidaysFS embed.FS

const (
	gridDays   = 42 // 6 周 × 7 天，恒定长度，前端不需要处理月份长度差异
	minYear    = 2000
	maxYear    = 2100
	dateLayout = "2006-01-02"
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

type Day struct {
	Date       string
	InMonth    bool
	IsToday    bool
	LunarLabel string
	JieQi      string
	Holiday    string
}

type MonthView struct {
	Year           int
	Month          int
	Today          string
	HasHolidayData bool
	Days           []Day
}

// Service 是纯无状态万年历服务：个人日程与周期任务已统一迁入 todo 模块。
type Service struct {
	now func() time.Time
}

var siteLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func NewService() *Service {
	return &Service{
		now: func() time.Time { return time.Now().In(siteLocation) },
	}
}

// Month 返回指定年月的 42 格公历、农历、节气与节假日视图。
func (s *Service) Month(year, month int) (MonthView, error) {
	if err := validateYearMonth(year, month); err != nil {
		return MonthView{}, err
	}
	return BuildMonth(year, month, s.now()), nil
}

// BuildMonth 是纯计算：42 格网格 + 农历 + 节气 + 节假日，不碰数据库。
func BuildMonth(year, month int, today time.Time) MonthView {
	table := holidays()
	start, _ := gridRange(year, month)
	todayStr := today.Format(dateLayout)

	days := make([]Day, 0, gridDays)
	for i := 0; i < gridDays; i++ {
		d := start.AddDate(0, 0, i)
		key := d.Format(dateLayout)
		lunar := lunarcal.NewSolarFromYmd(d.Year(), int(d.Month()), d.Day()).GetLunar()
		jieQi := lunar.GetJieQi()

		days = append(days, Day{
			Date:       key,
			InMonth:    d.Year() == year && int(d.Month()) == month,
			IsToday:    key == todayStr,
			LunarLabel: lunarLabel(lunar, jieQi),
			JieQi:      jieQi,
			Holiday:    table.days[key],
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
