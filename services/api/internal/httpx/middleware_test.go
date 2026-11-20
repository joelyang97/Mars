package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSameOriginOnly(t *testing.T) {
	allowlist := []string{"https://site.example"}

	cases := []struct {
		name       string
		origin     string
		host       string
		forwarded  string
		wantStatus int
	}{
		{name: "无 Origin（curl/服务端调用）", origin: "", host: "127.0.0.1:8080", wantStatus: http.StatusNoContent},
		{name: "直连同源", origin: "http://127.0.0.1:8080", host: "127.0.0.1:8080", wantStatus: http.StatusNoContent},
		{name: "反代改写 Host，靠 X-Forwarded-Host 认回", origin: "http://localhost:3000", host: "127.0.0.1:8080", forwarded: "localhost:3000", wantStatus: http.StatusNoContent},
		{name: "白名单命中", origin: "https://site.example", host: "127.0.0.1:8080", wantStatus: http.StatusNoContent},
		{name: "跨站被拒", origin: "http://evil.example", host: "127.0.0.1:8080", wantStatus: http.StatusForbidden},
		{name: "Origin 为 null 被拒", origin: "null", host: "127.0.0.1:8080", wantStatus: http.StatusForbidden},
		{name: "端口不同且不在白名单被拒", origin: "http://localhost:9999", host: "127.0.0.1:8080", wantStatus: http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := SameOriginOnly(allowlist)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))

			req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.forwarded != "" {
				req.Header.Set("X-Forwarded-Host", tc.forwarded)
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("状态码 = %d，期望 %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

func TestSameOriginOnlySkipsSafeMethods(t *testing.T) {
	handler := SameOriginOnly(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET 不应被拦截，得到 %d", rec.Code)
	}
}
