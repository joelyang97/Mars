package authn

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
)

func TestRequireOwner(t *testing.T) {
	cases := []struct {
		role       string
		wantStatus int
	}{
		{"owner", http.StatusNoContent},
		{"editor", http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.role, func(t *testing.T) {
			middleware := &SessionMiddleware{
				Cfg: CookieConfig{Name: "sid"},
				Auth: func(context.Context, []byte) (*Principal, time.Time, error) {
					return &Principal{UserID: "u1", Role: c.role}, time.Now().Add(time.Hour), nil
				},
			}
			handler := middleware.RequireOwner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPost, "/api/rss/feeds", nil)
			req.AddCookie(&http.Cookie{Name: "sid", Value: "token"})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != c.wantStatus {
				t.Fatalf("期望 %d，实际 %d", c.wantStatus, rec.Code)
			}
			if c.role == "owner" {
				if cookie := rec.Header().Get("Set-Cookie"); !strings.Contains(cookie, "sid=token") {
					t.Fatalf("认证成功应续发会话 Cookie，实际 %q", cookie)
				}
			}
			if c.wantStatus == http.StatusForbidden {
				if cookie := rec.Header().Get("Set-Cookie"); cookie != "" {
					t.Fatalf("403 拒绝时不应下发 Set-Cookie，实际 %q", cookie)
				}
				var body struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("响应不是合法 JSON: %v", err)
				}
				if body.Error.Code != string(errs.CodeForbidden) {
					t.Fatalf("期望 forbidden，实际 %q", body.Error.Code)
				}
			}
		})
	}
}

func TestRequireUserSkipsCookieWhenNotRenewed(t *testing.T) {
	middleware := &SessionMiddleware{
		Cfg: CookieConfig{Name: "sid"},
		Auth: func(context.Context, []byte) (*Principal, time.Time, error) {
			return &Principal{UserID: "u1", Role: "owner"}, time.Time{}, nil
		},
	}
	handler := middleware.RequireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "sid", Value: "token"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("期望 204，实际 %d", rec.Code)
	}
	if cookie := rec.Header().Get("Set-Cookie"); cookie != "" {
		t.Fatalf("未续期时不应下发 Set-Cookie，实际 %q", cookie)
	}
}
