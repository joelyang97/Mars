package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestPasswordResetRejectsStaleLoginAndRehash(t *testing.T) {
	for _, keepSessions := range []bool{false, true} {
		t.Run(map[bool]string{false: "revoke", true: "keep"}[keepSessions], func(t *testing.T) {
			pool := testdb.Open(t)
			repo := NewRepo(pool)
			ctx := t.Context()
			userID := uuid.NewString()
			if err := repo.CreateUser(ctx, userID, "reset@example.com", "old-hash", "", "owner"); err != nil {
				t.Fatal(err)
			}
			verified, err := repo.UserByEmail(ctx, "reset@example.com")
			if err != nil {
				t.Fatal(err)
			}
			expires := time.Now().Add(time.Hour)
			if _, err := repo.CreateSession(ctx, []byte("existing"), verified, "", expires, expires, "", ""); err != nil {
				t.Fatal(err)
			}
			revoked, err := repo.ChangePassword(ctx, userID, "reset-hash", keepSessions)
			if err != nil {
				t.Fatal(err)
			}
			if revoked != map[bool]int{false: 1, true: 0}[keepSessions] {
				t.Fatalf("吊销数量错误: %d", revoked)
			}
			if _, err := repo.CreateSession(ctx, []byte("stale"), verified, "stale-rehash", expires, expires, "", ""); !errors.Is(err, ErrNotFound) {
				t.Fatalf("旧密码验证结果应失效，实际 %v", err)
			}
			current, err := repo.UserByEmail(ctx, verified.Email)
			if err != nil || current.PasswordHash != "reset-hash" {
				t.Fatal("旧 rehash 不应覆盖重置密码")
			}
			_, _, _, err = repo.SessionUser(ctx, []byte("existing"))
			if keepSessions && err != nil || !keepSessions && !errors.Is(err, ErrNotFound) {
				t.Fatalf("会话保留策略错误: %v", err)
			}
		})
	}
}

func TestPasswordResetRollsBackWhenRevocationFails(t *testing.T) {
	pool := testdb.Open(t)
	repo := NewRepo(pool)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := repo.CreateUser(ctx, userID, "rollback@example.com", "old-hash", "", "owner"); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `
		CREATE FUNCTION reject_session_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'test revocation failure'; END $$;
		CREATE TRIGGER reject_session_delete BEFORE DELETE ON sessions
		FOR EACH STATEMENT EXECUTE FUNCTION reject_session_delete()`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ChangePassword(ctx, userID, "new-hash", false); err == nil {
		t.Fatal("吊销失败应使整个事务失败")
	}
	user, err := repo.UserByEmail(ctx, "rollback@example.com")
	if err != nil || user.PasswordHash != "old-hash" {
		t.Fatal("吊销失败后密码必须保持原值")
	}
}
