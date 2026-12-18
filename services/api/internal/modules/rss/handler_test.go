package rss

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A5：handler 自己的登录态校验是纵深防御的第二道闸。
// 用零值 service 构造：没有认证主体时 handler 必须在触碰 service 之前就返回 401，
// 所以这条用例完全不依赖数据库。
func TestHandlersRejectAnonymous(t *testing.T) {
	h := &Handler{}

	cases := []struct {
		name string
		call func(http.ResponseWriter, *http.Request)
	}{
		{"GET /api/rss/feeds", h.Feeds},
		{"POST /api/rss/feeds", h.CreateFeed},
		{"DELETE /api/rss/feeds/{id}", h.DeleteFeed},
		{"POST /api/rss/feeds/{id}/refresh", h.RefreshFeed},
		{"POST /api/rss/refresh", h.RefreshAll},
		{"GET /api/rss/items", h.Items},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/rss/x", nil)
			c.call(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("期望 401，实际 %d", rec.Code)
			}
			var body struct {
				Error struct {
					Code      string `json:"code"`
					Message   string `json:"message"`
					RequestID string `json:"requestId"`
				} `json:"error"`
				RequestID string `json:"requestId"`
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

// 零值 service 上也必须安全：校验先于任何 repo 访问，不会 panic。
func TestRequirePrincipalDoesNotTouchService(t *testing.T) {
	if requirePrincipal(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil)) {
		t.Fatal("无认证主体时应返回 false")
	}
}

func TestExplicitZeroItemLimitIsRejected(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/rss/items?limit=0", nil)
	if _, err := queryLimit(req); !isValidation(err) {
		t.Fatalf("显式 limit=0 应返回 validation_failed，实际 %v", err)
	}
}

func TestRejectFeedURLWithUserInfo(t *testing.T) {
	if _, err := normalizeFeedURL("https://user@example.test/feed"); !isValidation(err) {
		t.Fatalf("URL 中的用户信息应被拒绝，实际 %v", err)
	}
}
