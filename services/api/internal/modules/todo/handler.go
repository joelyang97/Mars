package todo

import (
	"net/http"
	"strconv"
	"time"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// --- Response DTOs ---

type tagResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	ItemCount int    `json:"itemCount,omitempty"`
}

type recurrenceResponse struct {
	Type       string `json:"type"`
	Interval   int    `json:"interval,omitempty"`
	Weekdays   []int  `json:"weekdays,omitempty"`
	Month      int    `json:"month,omitempty"`
	DayOfMonth int    `json:"dayOfMonth,omitempty"`
	LunarMonth int    `json:"lunarMonth,omitempty"`
	LunarDay   int    `json:"lunarDay,omitempty"`
}

type itemResponse struct {
	ID                string              `json:"id"`
	Kind              string              `json:"kind"`
	Title             string              `json:"title"`
	Note              string              `json:"note"`
	DueDate           *string             `json:"dueDate"`
	Status            string              `json:"status"`
	CompletedAt       *string             `json:"completedAt"`
	IsActive          bool                `json:"isActive"`
	StartDate         *string             `json:"startDate"`
	ActiveFrom        *string             `json:"activeFrom"`
	EndDate           *string             `json:"endDate"`
	Recurrence        *recurrenceResponse `json:"recurrence"`
	RecurrenceSummary string              `json:"recurrenceSummary"`
	Tags              []tagResponse       `json:"tags"`
}

type entryResponse struct {
	EntryKey          string        `json:"entryKey"`
	ItemID            string        `json:"itemId"`
	Kind              string        `json:"kind"`
	Title             string        `json:"title"`
	Note              string        `json:"note"`
	ScheduledDate     *string       `json:"scheduledDate"`
	EffectiveDate     *string       `json:"effectiveDate"`
	IsRescheduled     bool          `json:"isRescheduled"`
	Status            string        `json:"status"`
	CompletedAt       *string       `json:"completedAt"`
	RecurrenceSummary string        `json:"recurrenceSummary"`
	Tags              []tagResponse `json:"tags"`
}

type boardResponse struct {
	Today      string          `json:"today"`
	Overdue    []entryResponse `json:"overdue"`
	TodayItems []entryResponse `json:"todayItems"`
	Upcoming   []entryResponse `json:"upcoming"`
	Undated    []entryResponse `json:"undated"`
}

type recurringRuleResponse struct {
	Item              itemResponse `json:"item"`
	RecurrenceSummary string       `json:"recurrenceSummary"`
	NextDate          *string      `json:"nextDate"`
	OverdueCount      int          `json:"overdueCount"`
}

type historyItemResponse struct {
	EntryKey          string        `json:"entryKey"`
	ItemID            string        `json:"itemId"`
	Kind              string        `json:"kind"`
	Title             string        `json:"title"`
	Note              string        `json:"note"`
	ScheduledDate     *string       `json:"scheduledDate"`
	EffectiveDate     *string       `json:"effectiveDate"`
	Status            string        `json:"status"`
	CompletedAt       string        `json:"completedAt"`
	RecurrenceSummary string        `json:"recurrenceSummary"`
	Tags              []tagResponse `json:"tags"`
}

type recurrencePreviewResponse struct {
	Dates             []string `json:"dates"`
	RecurrenceSummary string   `json:"recurrenceSummary"`
}

// --- Handlers ---

func (h *Handler) ListTags(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	tags, err := h.svc.ListTags(r.Context(), user.UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tags": toTagResponses(tags, true)})
}

func (h *Handler) CreateTag(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	var in TagInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	tag, err := h.svc.CreateTag(r.Context(), user.UserID, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"tag": toTagResponse(tag, false)})
}

func (h *Handler) UpdateTag(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	var in TagInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	tag, err := h.svc.UpdateTag(r.Context(), user.UserID, r.PathValue("id"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tag": toTagResponse(tag, false)})
}

func (h *Handler) DeleteTag(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteTag(r.Context(), user.UserID, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) Board(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	upcomingDays := 0
	if raw := r.URL.Query().Get("upcomingDays"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			httpx.WriteError(w, r, errs.New(errs.CodeValidation, http.StatusBadRequest, "upcomingDays 必须是正整数"))
			return
		}
		upcomingDays = v
	}
	view, err := h.svc.Board(r.Context(), user.UserID, BoardQuery{
		UpcomingDays: upcomingDays,
		TagID:        r.URL.Query().Get("tagId"),
		Query:        r.URL.Query().Get("q"),
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, boardResponse{
		Today:      view.Today,
		Overdue:    toEntryResponses(view.Overdue),
		TodayItems: toEntryResponses(view.TodayItems),
		Upcoming:   toEntryResponses(view.Upcoming),
		Undated:    toEntryResponses(view.Undated),
	})
}

func (h *Handler) Occurrences(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	entries, err := h.svc.OccurrencesBetween(r.Context(), user.UserID, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entries": toEntryResponses(entries)})
}

func (h *Handler) ListRecurring(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	rules, err := h.svc.ListRecurring(r.Context(), user.UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]recurringRuleResponse, 0, len(rules))
	for _, rule := range rules {
		out = append(out, recurringRuleResponse{
			Item:              toItemResponse(rule.Item),
			RecurrenceSummary: rule.RecurrenceSummary,
			NextDate:          strPtrOrNil(rule.NextDate),
			OverdueCount:      rule.OverdueCount,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func (h *Handler) ListHistory(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			httpx.WriteError(w, r, errs.New(errs.CodeValidation, http.StatusBadRequest, "limit 必须是正整数"))
			return
		}
		limit = v
	}
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			httpx.WriteError(w, r, errs.New(errs.CodeValidation, http.StatusBadRequest, "offset 必须是非负整数"))
			return
		}
		offset = v
	}
	page, err := h.svc.ListHistory(r.Context(), user.UserID, r.URL.Query().Get("tagId"), limit, offset)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]historyItemResponse, 0, len(page.Items))
	for _, item := range page.Items {
		out = append(out, historyItemResponse{
			EntryKey:          item.EntryKey,
			ItemID:            item.ItemID,
			Kind:              string(item.Kind),
			Title:             item.Title,
			Note:              item.Note,
			ScheduledDate:     strPtrOrNil(item.ScheduledDate),
			EffectiveDate:     strPtrOrNil(item.EffectiveDate),
			Status:            string(item.Status),
			CompletedAt:       item.CompletedAt.UTC().Format(time.RFC3339),
			RecurrenceSummary: item.RecurrenceSummary,
			Tags:              toTagResponses(item.Tags, false),
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out, "total": page.Total})
}

func (h *Handler) PreviewRecurrence(w http.ResponseWriter, r *http.Request) {
	if _, ok := requirePrincipal(w, r); !ok {
		return
	}
	var in PreviewRecurrenceInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	preview, err := h.svc.PreviewRecurrence(in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, recurrencePreviewResponse{
		Dates:             preview.Dates,
		RecurrenceSummary: preview.RecurrenceSummary,
	})
}

func (h *Handler) CreateItem(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	var in CreateItemInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	item, err := h.svc.CreateItem(r.Context(), user.UserID, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"item": toItemResponse(item)})
}

func (h *Handler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	var in UpdateItemInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	item, err := h.svc.UpdateItem(r.Context(), user.UserID, r.PathValue("id"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"item": toItemResponse(item)})
}

func (h *Handler) DeleteItem(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteItem(r.Context(), user.UserID, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) CompleteOnce(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	if err := h.svc.CompleteOnce(r.Context(), user.UserID, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) UncompleteOnce(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	if err := h.svc.UncompleteOnce(r.Context(), user.UserID, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) CompleteOccurrence(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	if err := h.svc.CompleteOccurrence(r.Context(), user.UserID, r.PathValue("id"), r.PathValue("scheduledDate")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) UncompleteOccurrence(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	if err := h.svc.UncompleteOccurrence(r.Context(), user.UserID, r.PathValue("id"), r.PathValue("scheduledDate")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) SkipOccurrence(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	if err := h.svc.SkipOccurrence(r.Context(), user.UserID, r.PathValue("id"), r.PathValue("scheduledDate")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) RescheduleOccurrence(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	var in RescheduleInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.svc.RescheduleOccurrence(r.Context(), user.UserID, r.PathValue("id"), r.PathValue("scheduledDate"), in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) SkipAllOverdue(w http.ResponseWriter, r *http.Request) {
	user, ok := requirePrincipal(w, r)
	if !ok {
		return
	}
	var in SkipAllOverdueInput
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	count, err := h.svc.SkipAllOverdue(r.Context(), user.UserID, in.ItemID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"skippedCount": count})
}

// --- Mappers ---

func requirePrincipal(w http.ResponseWriter, r *http.Request) (*authn.Principal, bool) {
	user, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return nil, false
	}
	return user, true
}

func toTagResponse(t Tag, withCount bool) tagResponse {
	res := tagResponse{ID: t.ID, Name: t.Name, Color: t.Color}
	if withCount {
		res.ItemCount = t.ItemCount
	}
	return res
}

func toTagResponses(tags []Tag, withCount bool) []tagResponse {
	out := make([]tagResponse, 0, len(tags))
	for _, t := range tags {
		out = append(out, toTagResponse(t, withCount))
	}
	return out
}

func toItemResponse(item Item) itemResponse {
	res := itemResponse{
		ID:          item.ID,
		Kind:        string(item.Kind),
		Title:       item.Title,
		Note:        item.Note,
		DueDate:     strPtrOrNil(item.DueDate),
		Status:      string(item.Status),
		CompletedAt: timePtrOrNil(item.CompletedAt),
		IsActive:    item.IsActive,
		StartDate:   strPtrOrNil(item.StartDate),
		ActiveFrom:  strPtrOrNil(item.ActiveFrom),
		EndDate:     strPtrOrNil(item.EndDate),
		Tags:        toTagResponses(item.Tags, false),
	}
	if item.Kind == KindRecurring {
		rec := &recurrenceResponse{
			Type:     string(item.Recurrence.Type),
			Interval: item.Recurrence.Interval,
			Weekdays: item.Recurrence.Weekdays,
		}
		switch item.Recurrence.Type {
		case RecurrenceMonthlyDay, RecurrenceYearly:
			rec.Month = item.Recurrence.Month
			rec.DayOfMonth = item.Recurrence.Day
		case RecurrenceLunarMonthlyDay, RecurrenceLunarYearly:
			rec.LunarMonth = item.Recurrence.Month
			rec.LunarDay = item.Recurrence.Day
		}
		res.Recurrence = rec
		res.RecurrenceSummary = FormatRecurrenceSummary(item.Recurrence)
	}
	return res
}

func toEntryResponses(entries []Entry) []entryResponse {
	out := make([]entryResponse, 0, len(entries))
	for _, e := range entries {
		out = append(out, entryResponse{
			EntryKey:          e.EntryKey,
			ItemID:            e.ItemID,
			Kind:              string(e.Kind),
			Title:             e.Title,
			Note:              e.Note,
			ScheduledDate:     strPtrOrNil(e.ScheduledDate),
			EffectiveDate:     strPtrOrNil(e.EffectiveDate),
			IsRescheduled:     e.IsRescheduled,
			Status:            string(e.Status),
			CompletedAt:       timePtrOrNil(e.CompletedAt),
			RecurrenceSummary: e.RecurrenceSummary,
			Tags:              toTagResponses(e.Tags, false),
		})
	}
	return out
}

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

func timePtrOrNil(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.UTC().Format(time.RFC3339)
	return &v
}
