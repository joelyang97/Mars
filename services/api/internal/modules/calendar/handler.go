package calendar

import (
	"net/http"
	"strconv"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

type dayResponse struct {
	Date       string `json:"date"`
	InMonth    bool   `json:"inMonth"`
	IsToday    bool   `json:"isToday"`
	LunarLabel string `json:"lunarLabel"`
	JieQi      string `json:"jieQi"`
	Holiday    string `json:"holiday"`
}

type monthResponse struct {
	Year           int           `json:"year"`
	Month          int           `json:"month"`
	Today          string        `json:"today"`
	HasHolidayData bool          `json:"hasHolidayData"`
	Days           []dayResponse `json:"days"`
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Month(w http.ResponseWriter, r *http.Request) {
	if _, ok := authn.PrincipalFrom(r.Context()); !ok {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return
	}
	year, err := queryInt(r, "year")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	month, err := queryInt(r, "month")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	view, err := h.svc.Month(year, month)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toMonthResponse(view))
}

func queryInt(r *http.Request, key string) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return 0, errs.New(errs.CodeValidation, http.StatusBadRequest, "缺少参数 "+key)
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errs.New(errs.CodeValidation, http.StatusBadRequest, "参数 "+key+" 必须是整数")
	}
	return v, nil
}

func toMonthResponse(v MonthView) monthResponse {
	days := make([]dayResponse, 0, len(v.Days))
	for _, d := range v.Days {
		days = append(days, dayResponse{
			Date:       d.Date,
			InMonth:    d.InMonth,
			IsToday:    d.IsToday,
			LunarLabel: d.LunarLabel,
			JieQi:      d.JieQi,
			Holiday:    d.Holiday,
		})
	}
	return monthResponse{
		Year:           v.Year,
		Month:          v.Month,
		Today:          v.Today,
		HasHolidayData: v.HasHolidayData,
		Days:           days,
	}
}
