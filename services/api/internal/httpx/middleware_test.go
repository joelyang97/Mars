package httpx

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
)

func TestSameOriginOnly(t *testing.T) {
	allowlist := []string{"https://site.example"}

	cases := []struct {
		name       string
		origin     string
		host       string
		forwarded  string
		proto      string
		untrusted  bool
		wantStatus int
	}{
		{name: "无 Origin（curl/服务端调用）", origin: "", host: "127.0.0.1:8080", wantStatus: http.StatusNoContent},
		{name: "直连同源", origin: "http://127.0.0.1:8080", host: "127.0.0.1:8080", wantStatus: http.StatusNoContent},
		{name: "可信反代的完整来源", origin: "https://proxy.example", host: "127.0.0.1:8080", forwarded: "proxy.example", proto: "https", wantStatus: http.StatusNoContent},
		{name: "不可信对端的转发头被拒", origin: "https://proxy.example", host: "127.0.0.1:8080", forwarded: "proxy.example", proto: "https", untrusted: true, wantStatus: http.StatusForbidden},
		{name: "同主机不同协议被拒", origin: "https://127.0.0.1:8080", host: "127.0.0.1:8080", wantStatus: http.StatusForbidden},
		{name: "白名单不同协议被拒", origin: "http://site.example", host: "127.0.0.1:8080", wantStatus: http.StatusForbidden},
		{name: "白名单默认端口等价", origin: "https://site.example:443", host: "127.0.0.1:8080", wantStatus: http.StatusNoContent},
		{name: "转发协议不同被拒", origin: "http://proxy.example", host: "127.0.0.1:8080", forwarded: "proxy.example", proto: "https", wantStatus: http.StatusForbidden},
		{name: "存在转发头时拒绝后端内部 Host 来源", origin: "http://127.0.0.1:8080", host: "127.0.0.1:8080", forwarded: "proxy.example", proto: "https", wantStatus: http.StatusForbidden},
		{name: "白名单命中", origin: "https://site.example", host: "127.0.0.1:8080", wantStatus: http.StatusNoContent},
		{name: "跨站被拒", origin: "http://evil.example", host: "127.0.0.1:8080", wantStatus: http.StatusForbidden},
		{name: "Origin 为 null 被拒", origin: "null", host: "127.0.0.1:8080", wantStatus: http.StatusForbidden},
		{name: "端口不同且不在白名单被拒", origin: "http://localhost:9999", host: "127.0.0.1:8080", wantStatus: http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := SameOriginOnly(allowlist, []string{"127.0.0.1"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))

			req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
			req.Host = tc.host
			req.RemoteAddr = "127.0.0.1:1234"
			if tc.untrusted {
				req.RemoteAddr = "192.0.2.1:1234"
			}
			if tc.proto != "" {
				req.Header.Set("X-Forwarded-Proto", tc.proto)
			}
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
	handler := SameOriginOnly(nil, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

func TestRealIPIgnoresInvalidForwardedFor(t *testing.T) {
	handler := RealIP([]string{"127.0.0.1"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := ClientIP(r); got != "127.0.0.1" {
			t.Fatalf("无效 XFF 应回退到对端地址，实际 %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.RemoteAddr = "127.0.0.1:4567"
	req.Header.Set("X-Forwarded-For", "not-an-ip")
	handler.ServeHTTP(httptest.NewRecorder(), req)
}

type deadlineWriter struct {
	http.ResponseWriter
	deadlineSet bool
}

func (w *deadlineWriter) SetWriteDeadline(time.Time) error {
	w.deadlineSet = true
	return nil
}

func TestStatusRecorderSupportsWriteDeadline(t *testing.T) {
	base := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
	rec := &statusRecorder{ResponseWriter: base}
	if err := http.NewResponseController(rec).SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("SetWriteDeadline: %v", err)
	}
	if !base.deadlineSet {
		t.Fatal("statusRecorder 没有把 SetWriteDeadline 透到底层")
	}
}

func TestRequestIDRejectsUnsafeHeader(t *testing.T) {
	cases := []struct {
		name     string
		incoming string
		wantKept bool
	}{
		{"合法值保留", "req-abc_123.4", true},
		{"含换行丢弃", "bad\nid", false},
		{"含空格丢弃", "bad id", false},
		{"超长丢弃", strings.Repeat("a", maxRequestIDLen+1), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			handler := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = RequestIDFrom(r.Context())
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodGet, "/x", nil)
			req.Header.Set("X-Request-Id", tc.incoming)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if tc.wantKept && got != tc.incoming {
				t.Fatalf("期望保留 %q，实际 %q", tc.incoming, got)
			}
			if !tc.wantKept && (got == tc.incoming || !isValidRequestID(got)) {
				t.Fatalf("非法 requestId 应重新生成，实际 %q", got)
			}
		})
	}
}

func TestWriteErrorLogsInternalCauseAndRecoverLogsStack(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	h := RequestID(AccessLog(log)(Recover(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/panic" {
			panic("boom")
		}
		WriteError(w, r, errs.Internal(errors.New("db connection dropped")))
	}))))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/err", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("期望 500，实际 %d", rec.Code)
	}
	if !strings.Contains(buf.String(), "db connection dropped") {
		t.Fatalf("500 错误应记录底层原因，日志为: %s", buf.String())
	}

	buf.Reset()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("期望 500，实际 %d", rec.Code)
	}
	if !strings.Contains(buf.String(), "stack=") || !strings.Contains(buf.String(), "boom") {
		t.Fatalf("panic 恢复日志应包含调用栈，日志为: %s", buf.String())
	}
}

func TestForwardedHeaderValues(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(ClientIP(r)))
	})
	handler := RealIP([]string{"0:0:0:0:0:0:0:1", "127.0.0.1"})(SameOriginOnly(nil, []string{"127.0.0.1"})(next))
	for _, tc := range []struct {
		name, remote, origin string
		host, proto          []string
		body                 string
		status               int
	}{
		{"mapped proxy", "[::ffff:127.0.0.1]:1234", "https://site.test", []string{"site.test"}, []string{"https"}, "198.51.100.4", 200},
		{"canonical IPv6", "[::1]:1234", "", nil, nil, "198.51.100.4", 200},
		{"ambiguous host", "127.0.0.1:1234", "https://site.test", []string{"site.test", "other.test"}, []string{"https"}, "", 403},
		{"ambiguous proto", "127.0.0.1:1234", "https://site.test", []string{"site.test"}, []string{"https, http"}, "", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/write", nil)
			req.RemoteAddr = tc.remote
			req.Header.Set("Origin", tc.origin)
			req.Header["X-Forwarded-Host"] = tc.host
			req.Header["X-Forwarded-Proto"] = tc.proto
			req.Header.Add("X-Forwarded-For", "192.0.2.100")
			req.Header.Add("X-Forwarded-For", "192.0.2.101, ::ffff:198.51.100.4")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status || tc.body != "" && rec.Body.String() != tc.body {
				t.Fatalf("status=%d, response=%s", rec.Code, rec.Body)
			}
		})
	}
}
