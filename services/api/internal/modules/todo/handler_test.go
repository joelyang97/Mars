package todo

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/joelabx/mars/services/api/internal/authn"
)

func TestHandlersRejectAnonymous(t *testing.T) {
	h := &Handler{}

	cases := []struct {
		name string
		call func(http.ResponseWriter, *http.Request)
	}{
		{"GET /api/todo/tags", h.ListTags},
		{"POST /api/todo/tags", h.CreateTag},
		{"PATCH /api/todo/tags/{id}", h.UpdateTag},
		{"DELETE /api/todo/tags/{id}", h.DeleteTag},
		{"GET /api/todo/board", h.Board},
		{"GET /api/todo/occurrences", h.Occurrences},
		{"GET /api/todo/recurring", h.ListRecurring},
		{"GET /api/todo/history", h.ListHistory},
		{"POST /api/todo/recurrence/preview", h.PreviewRecurrence},
		{"POST /api/todo/items", h.CreateItem},
		{"PATCH /api/todo/items/{id}", h.UpdateItem},
		{"DELETE /api/todo/items/{id}", h.DeleteItem},
		{"POST /api/todo/items/{id}/complete", h.CompleteOnce},
		{"POST /api/todo/items/{id}/uncomplete", h.UncompleteOnce},
		{"POST /api/todo/items/{id}/occurrences/{scheduledDate}/complete", h.CompleteOccurrence},
		{"POST /api/todo/items/{id}/occurrences/{scheduledDate}/uncomplete", h.UncompleteOccurrence},
		{"POST /api/todo/items/{id}/occurrences/{scheduledDate}/skip", h.SkipOccurrence},
		{"POST /api/todo/items/{id}/occurrences/{scheduledDate}/reschedule", h.RescheduleOccurrence},
		{"POST /api/todo/overdue/skip-all", h.SkipAllOverdue},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/todo/x", nil)
			tc.call(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("期望 401，实际 %d", rec.Code)
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("响应不是合法 JSON: %v", err)
			}
			if body.Error.Code != "unauthorized" {
				t.Fatalf("期望 code=unauthorized，实际 %q", body.Error.Code)
			}
		})
	}
}

func TestValidateTagAndTitleNote(t *testing.T) {
	if _, _, err := validateTagInput(TagInput{Name: "  财务  ", Color: "#2f7f96"}); err != nil {
		t.Fatalf("合法标签不应报错: %v", err)
	}
	if _, _, err := validateTagInput(TagInput{Name: "", Color: ""}); err == nil {
		t.Fatal("空标签名应报错")
	}
	if _, _, err := validateTagInput(TagInput{Name: "测试", Color: "red"}); err == nil {
		t.Fatal("非 #RRGGBB 颜色应报错")
	}
	if _, _, err := validateTitleNote("  ", ""); err == nil {
		t.Fatal("空白标题应报错")
	}
	if _, _, err := validateTitleNote("正常", "含\x00字符"); err == nil {
		t.Fatal("含 NUL 字符应报错")
	}
}

func newAuthedTodoMux() *http.ServeMux {
	svc := NewService(nil)
	h := NewHandler(svc)
	mux := http.NewServeMux()
	requireUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := authn.WithPrincipal(r.Context(), &authn.Principal{UserID: "user-1"})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	h.Register(mux, requireUser)
	return mux
}

func TestPreviewRecurrenceHandler_Success(t *testing.T) {
	mux := newAuthedTodoMux()

	cases := []struct {
		name      string
		body      string
		wantDates []string
	}{
		{
			name:      "solar yearly feb 29 leap and non-leap",
			body:      `{"recurrence":{"type":"yearly","month":2,"dayOfMonth":29},"startDate":"2027-01-01"}`,
			wantDates: []string{"2027-02-28", "2028-02-29", "2029-02-28", "2030-02-28"},
		},
		{
			name:      "daily at 2100-12-31 stops at 2100",
			body:      `{"recurrence":{"type":"daily","interval":1},"startDate":"2100-12-31","count":4}`,
			wantDates: []string{"2100-12-31"},
		},
		{
			name:      "daily with activeFrom respects resumed start boundary",
			body:      `{"recurrence":{"type":"daily","interval":3},"startDate":"2026-12-01","activeFrom":"2026-12-05","count":4}`,
			wantDates: []string{"2026-12-07", "2026-12-10", "2026-12-13", "2026-12-16"},
		},
		{
			name:      "lunar yearly last day previews solar dates",
			body:      `{"recurrence":{"type":"lunar_yearly_last_day"},"startDate":"2026-01-01","count":4}`,
			wantDates: []string{"2026-02-16", "2027-02-05", "2028-01-25", "2029-02-12"},
		},
		{
			name:      "lunar monthly day includes leap month",
			body:      `{"recurrence":{"type":"lunar_monthly_day","lunarDay":1},"startDate":"2025-06-20","count":3}`,
			wantDates: []string{"2025-06-25", "2025-07-25", "2025-08-23"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/todo/recurrence/preview", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("期望 200，实际 %d: %s", rec.Code, rec.Body.String())
			}
			var resp struct {
				Dates             []string `json:"dates"`
				RecurrenceSummary string   `json:"recurrenceSummary"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("响应不是合法 JSON: %v", err)
			}
			if !reflect.DeepEqual(resp.Dates, tc.wantDates) {
				t.Fatalf("dates=%v, want %v", resp.Dates, tc.wantDates)
			}
			if resp.RecurrenceSummary == "" {
				t.Fatalf("期望返回非空 recurrenceSummary")
			}
		})
	}

	t.Run("count above max is clamped safely", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/todo/recurrence/preview", bytes.NewBufferString(
			`{"recurrence":{"type":"daily","interval":1},"startDate":"2026-01-01","count":100}`,
		))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("期望 200，实际 %d: %s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Dates []string `json:"dates"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("响应不是合法 JSON: %v", err)
		}
		if len(resp.Dates) != maxPreviewCount {
			t.Fatalf("期望最多返回 %d 条，实际 %d 条", maxPreviewCount, len(resp.Dates))
		}
	})
}

func TestPreviewRecurrenceHandler_ValidationErrors(t *testing.T) {
	mux := newAuthedTodoMux()

	cases := []struct {
		name        string
		contentType string
		body        string
		wantStatus  int
		wantMsgPart string
	}{
		{
			name:        "yearly april 31 rejected",
			contentType: "application/json",
			body:        `{"recurrence":{"type":"yearly","month":4,"dayOfMonth":31},"startDate":"2026-01-01"}`,
			wantStatus:  http.StatusBadRequest,
			wantMsgPart: "4 月的日期必须在 1–30 之间",
		},
		{
			name:        "yearly feb 30 rejected",
			contentType: "application/json",
			body:        `{"recurrence":{"type":"yearly","month":2,"dayOfMonth":30},"startDate":"2026-01-01"}`,
			wantStatus:  http.StatusBadRequest,
			wantMsgPart: "2 月的日期必须在 1–29 之间",
		},
		{
			name:        "endDate before startDate rejected",
			contentType: "application/json",
			body:        `{"recurrence":{"type":"daily","interval":1},"startDate":"2026-12-10","endDate":"2026-12-01"}`,
			wantStatus:  http.StatusBadRequest,
			wantMsgPart: "结束日期不能早于开始日期",
		},
		{
			name:        "interval above 365 rejected",
			contentType: "application/json",
			body:        `{"recurrence":{"type":"daily","interval":366},"startDate":"2026-01-01"}`,
			wantStatus:  http.StatusBadRequest,
			wantMsgPart: "daily 间隔必须在 1–365 之间",
		},
		{
			name:        "startDate year 2101 rejected",
			contentType: "application/json",
			body:        `{"recurrence":{"type":"daily","interval":1},"startDate":"2101-01-01"}`,
			wantStatus:  http.StatusBadRequest,
			wantMsgPart: "2000-01-01 至 2100-12-31",
		},
		{
			name:        "missing recurrence rejected",
			contentType: "application/json",
			body:        `{"startDate":"2026-01-01"}`,
			wantStatus:  http.StatusBadRequest,
			wantMsgPart: "recurrence",
		},
		{
			name:        "negative count rejected",
			contentType: "application/json",
			body:        `{"recurrence":{"type":"daily","interval":1},"startDate":"2026-01-01","count":-1}`,
			wantStatus:  http.StatusBadRequest,
			wantMsgPart: "count",
		},
		{
			name:        "unknown json field rejected",
			contentType: "application/json",
			body:        `{"recurrence":{"type":"daily","interval":1},"unknownField":true}`,
			wantStatus:  http.StatusBadRequest,
			wantMsgPart: "",
		},
		{
			name:        "non-json content-type rejected with 415",
			contentType: "text/plain",
			body:        `{"recurrence":{"type":"daily","interval":1}}`,
			wantStatus:  http.StatusUnsupportedMediaType,
			wantMsgPart: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/todo/recurrence/preview", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("期望 %d，实际 %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			var body struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("响应不是合法 JSON: %v", err)
			}
			if body.Error.Code != "validation_failed" {
				t.Fatalf("期望 code=validation_failed，实际 %q", body.Error.Code)
			}
			if tc.wantMsgPart != "" && !strings.Contains(body.Error.Message, tc.wantMsgPart) {
				t.Fatalf("期望错误信息包含 %q，实际 %q", tc.wantMsgPart, body.Error.Message)
			}
		})
	}
}
