package worldclock

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandlersRejectAnonymous(t *testing.T) {
	h := &Handler{}

	cases := []struct {
		name string
		call func(http.ResponseWriter, *http.Request)
	}{
		{"GET /api/world-clock/zones", h.Zones},
		{"POST /api/world-clock/zones", h.Add},
		{"DELETE /api/world-clock/zones/{id}", h.Delete},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/world-clock/zones", nil)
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
