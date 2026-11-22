package calendar

import (
	"net/http"
	"strconv"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

type eventResponse struct {
	ID    string `json:"id"`
	Date  string `json:"date"`
	Title string `json:"title"`
	Note  string `json:"note"`
}

type dayResponse struct {
	Date       string          `json:"date"`
	InMonth    bool            `json:"inMonth"`
	IsToday    bool            `json:"isToday"`
	LunarLabel string          `json:"lunarLabel"`
	JieQi      string          `json:"jieQi"`
	Holiday    string          `json:"holiday"`
	Events     []eventResponse `json:"events"`
}

type monthResponse struct {
	Year           int           `json:"year"`
	Month          int           `json:"month"`
	Today          string        `json:"today"`
	HasHolidayData bool          `json:"hasHolidayData"`
	Days           []dayResponse `json:"days"`
}

type createEventResponse struct {
	Event eventResponse `json:"event"`
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Month(w http.ResponseWriter, r *http.Request) {
	user, ok := authn.PrincipalFrom(r.Context())
	if !ok {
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
	view, err := h.svc.Month(r.Context(), user.UserID, year, month)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toMonthResponse(view))
}

func (h *Handler) CreateEvent(w http.ResponseWriter, r *http.Request) {
	user, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return
	}
	var in EventInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	e, err := h.svc.CreateEvent(r.Context(), user.UserID, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, createEventResponse{Event: toEventResponse(e)})
}

func (h *Handler) DeleteEvent(w http.ResponseWriter, r *http.Request) {
	user, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return
	}
	if err := h.svc.DeleteEvent(r.Context(), user.UserID, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
		events := make([]eventResponse, 0, len(d.Events))
		for _, e := range d.Events {
			events = append(events, toEventResponse(e))
		}
		days = append(days, dayResponse{
			Date:       d.Date,
			InMonth:    d.InMonth,
			IsToday:    d.IsToday,
			LunarLabel: d.LunarLabel,
			JieQi:      d.JieQi,
			Holiday:    d.Holiday,
			Events:     events,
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

func toEventResponse(e Event) eventResponse {
	return eventResponse{ID: e.ID, Date: e.Date, Title: e.Title, Note: e.Note}
}
