package calendar

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A5：handler 层的登录态校验不得依赖数据库。
// 零值 service 下 handler 会在调用 service 之前返回 401。
func TestHandlersRejectAnonymous(t *testing.T) {
	h := &Handler{}

	cases := []struct {
		name string
		call func(http.ResponseWriter, *http.Request)
	}{
		{"GET /api/calendar/month", h.Month},
		{"POST /api/calendar/events", h.CreateEvent},
		{"DELETE /api/calendar/events/{id}", h.DeleteEvent},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/calendar/x", nil)
			c.call(rec, req)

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
