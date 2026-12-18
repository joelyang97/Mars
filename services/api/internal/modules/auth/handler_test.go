package auth

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/ratelimit"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestLoginHandlerRejectsInvalidInputAndReturnsRetryAfter(t *testing.T) {
	svc := &Service{acctLim: ratelimit.New(1, time.Minute)}
	svc.acctLim.Allow("acct:limited@example.test")
	handler := NewHandler(svc, authn.CookieConfig{Name: "test_sid"})
	for _, tc := range []struct {
		name, body, code string
		status           int
	}{
		{"unknown field", "{\"extra\":1}", "validation_failed", 400},
		{"nul in email", "{\"email\":\"nul\\u0000@example.test\",\"password\":\"test input\"}", "validation_failed", 400},
		{"rate limited", "{\"email\":\"limited@example.test\",\"password\":\"test input\"}", "too_many_requests", 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.Login(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) || rec.Header().Get("Set-Cookie") != "" {
				t.Fatalf("status=%d, body=%s", rec.Code, rec.Body)
			}
			if tc.status == 429 && rec.Header().Get("Retry-After") != "60" {
				t.Fatalf("Retry-After=%s", rec.Header().Get("Retry-After"))
			}
		})
	}
}

func TestSessionRenewalAndLogoutCookies(t *testing.T) {
	pool := testdb.Open(t)
	repo := NewRepo(pool)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := repo.CreateUser(ctx, userID, "cookie@example.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	user, err := repo.UserByEmail(ctx, "cookie@example.test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	idle, absolute := now.Add(10*time.Minute), now.Add(30*time.Minute)
	const token = "local-session-fixture"
	hash := authn.HashToken(token)
	if _, err := repo.CreateSession(ctx, hash, user, "", idle, absolute, "", ""); err != nil {
		t.Fatal(err)
	}
	cfg := authn.CookieConfig{Name: "test_sid"}
	svc := &Service{repo: repo, log: slog.New(slog.NewTextHandler(io.Discard, nil)), idle: time.Hour}
	session := &authn.SessionMiddleware{Cfg: cfg, Auth: svc.Authenticate}
	mux := http.NewServeMux()
	NewHandler(svc, cfg).Register(mux, session.RequireUser)
	call := func(method, route string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, route, nil)
		req.AddCookie(&http.Cookie{Name: cfg.Name, Value: token})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	first := call(http.MethodGet, "/api/auth/me")
	cookies := first.Result().Cookies()
	if first.Code != 200 || len(cookies) != 1 || !cookies[0].Expires.Equal(absolute) {
		t.Fatal("续期应只下发一个受绝对上限限制的 Cookie")
	}
	var lastSeen time.Time
	if err := pool.QueryRow(ctx, "SELECT last_seen_at FROM sessions WHERE token_hash=$1", hash).Scan(&lastSeen); err != nil {
		t.Fatal(err)
	}
	second := call(http.MethodGet, "/api/auth/me")
	var after time.Time
	if err := pool.QueryRow(ctx, "SELECT last_seen_at FROM sessions WHERE token_hash=$1", hash).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if second.Code != 200 || second.Header().Get("Set-Cookie") != "" || !after.Equal(lastSeen) {
		t.Fatal("达到绝对上限后继续读会话不应写库或续发 Cookie")
	}

	// 将过期时间放回续期窗口，触发器记录登出前是否发生过 UPDATE。
	if _, err := pool.Exec(ctx, "UPDATE sessions SET idle_expires_at=$2 WHERE token_hash=$1", hash, idle); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		CREATE SEQUENCE logout_touches;
		CREATE FUNCTION record_touch() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM nextval('logout_touches'); RETURN NEW; END $$;
		CREATE TRIGGER record_touch BEFORE UPDATE ON sessions
		FOR EACH ROW EXECUTE FUNCTION record_touch()`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{204, 401} {
		response := call(http.MethodPost, "/api/auth/logout")
		cookies := response.Result().Cookies()
		if response.Code != want || len(cookies) != 1 || cookies[0].MaxAge >= 0 {
			t.Fatalf("登出期望状态 %d 并清理 Cookie，实际 %d", want, response.Code)
		}
	}
	var touched bool
	if err := pool.QueryRow(ctx, "SELECT is_called FROM logout_touches").Scan(&touched); err != nil || touched {
		t.Fatalf("登出不应续期: %v", err)
	}
}

func TestAuthenticateRejectsSessionRevokedBeforeRenewal(t *testing.T) {
	pool := testdb.Open(t)
	repo := NewRepo(pool)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, hash, err := authn.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.NewString()
	if err := repo.CreateUser(ctx, userID, "revoked@example.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	user, err := repo.UserByEmail(ctx, "revoked@example.test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := repo.CreateSession(ctx, hash, user, "", now.Add(time.Minute), now.Add(time.Hour), "", ""); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var revoker int32
	if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&revoker); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE token_hash=$1", hash); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repo, log: slog.New(slog.NewTextHandler(io.Discard, nil)), idle: time.Hour}
	done := make(chan error, 1)
	go func() {
		_, _, err := svc.Authenticate(ctx, hash)
		done <- err
	}()
	// SELECT 可见尚未提交删除的行。等续期 UPDATE 阻塞后再提交删除。
	for {
		var blocked bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT FROM pg_stat_activity
				WHERE $1::int = ANY(pg_blocking_pids(pid)))`, revoker).Scan(&blocked); err != nil {
			t.Fatalf("等待续期 UPDATE: %v", err)
		}
		if blocked {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("续期在吊销提交前退出: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil || errs.From(err).Code != errs.CodeUnauthorized {
			t.Fatalf("并发吊销应返回 unauthorized，实际 %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
