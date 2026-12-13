package app

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/config"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestRequestMiddlewareAndHealth(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	handler := New(config.Config{CookieName: "test_sid", TrustedProxies: []string{"127.0.0.1"}}, nil, log).Handler
	for _, tc := range []struct {
		name, method, path, origin, marker string
		want                               int
	}{
		{"liveness", http.MethodGet, "/healthz", "", "{\"status\":\"ok\",\"version\":", 200},
		{"cross origin", http.MethodPost, "/api/auth/login", "https://other.test", "forbidden", 403},
		// 缺少数据库连接池会在探针内触发 panic，借此验证 Recover 与 AccessLog 的相对顺序。
		{"recovered panic", http.MethodGet, "/readyz", "", "internal", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.RemoteAddr = "127.0.0.1:50000"
			req.Header.Set("X-Request-Id", "request-test")
			req.Header.Set("X-Forwarded-For", "198.51.100.10")
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want || rec.Header().Get("X-Request-Id") != "request-test" || !strings.Contains(rec.Body.String(), tc.marker) {
				t.Fatalf("status=%d, body=%s", rec.Code, rec.Body)
			}
			for _, marker := range []string{"msg=http", "ip=198.51.100.10", "request_id=request-test"} {
				if !strings.Contains(logs.String(), marker) {
					t.Fatalf("访问日志中缺少 %s", marker)
				}
			}
			if tc.want == 500 && (!strings.Contains(logs.String(), "panic recovered") || !strings.Contains(logs.String(), "status=500")) {
				t.Fatal("恢复后的 500 应被记录在访问日志")
			}
		})
	}
}

func TestReadinessAndBackgroundSessionCleanup(t *testing.T) {
	pool := testdb.Open(t)
	log := slog.New(slog.DiscardHandler)
	app := New(config.Config{CookieName: "test_sid"}, pool, log)
	ok := httptest.NewRecorder()
	app.Handler.ServeHTTP(ok, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ok.Code != 200 || !strings.Contains(ok.Body.String(), "ready") {
		t.Fatalf("数据库就绪探针: %d %s", ok.Code, ok.Body)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	repo := auth.NewRepo(pool)
	id := uuid.NewString()
	if err := repo.CreateUser(ctx, id, "cleanup@example.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	user, err := repo.UserByEmail(ctx, "cleanup@example.test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, session := range []struct {
		hash       string
		idleExpiry time.Time
	}{
		{"expired", now.Add(-time.Minute)},
		{"active", now.Add(time.Minute)},
	} {
		if _, err := repo.CreateSession(ctx, []byte(session.hash), user, "", session.idleExpiry, now.Add(time.Hour), "", ""); err != nil {
			t.Fatal(err)
		}
	}
	wait := app.StartBackground(ctx)
	defer func() { cancel(); wait() }()
	for {
		var expired, active bool
		if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM sessions WHERE token_hash=$1), EXISTS (SELECT 1 FROM sessions WHERE token_hash=$2)", []byte("expired"), []byte("active")).Scan(&expired, &active); err != nil {
			t.Fatal(err)
		}
		if !active {
			t.Fatal("清理期间不应删除有效会话")
		}
		if !expired {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("启动后台任务后应清理过期会话")
		case <-time.After(10 * time.Millisecond):
		}
	}

	cancel()
	wait()
	pool.Close()
	unavailable := httptest.NewRecorder()
	app.Handler.ServeHTTP(unavailable, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if unavailable.Code != 500 || !strings.Contains(unavailable.Body.String(), "internal") {
		t.Fatalf("数据库不可用探针: %d %s", unavailable.Code, unavailable.Body)
	}
}
