package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joelabx/mars/services/api/internal/authn"
)

var ErrNotFound = errors.New("auth: 未找到")

type User struct {
	ID           string
	Email        string
	PasswordHash string
	DisplayName  string
	Role         string
	Disabled     bool
}

type Repo struct{ pool *pgxpool.Pool }

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// SQL 都收在这里：模块边界就是表边界，别的模块不许直接查 users / sessions。
func (r *Repo) UserByEmail(ctx context.Context, email string) (User, error) {
	const q = `
		SELECT id::text, email, password_hash, display_name, role, disabled_at IS NOT NULL
		FROM users
		WHERE lower(email) = lower($1)`
	var u User
	err := r.pool.QueryRow(ctx, q, email).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.DisplayName, &u.Role, &u.Disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func (r *Repo) CreateSession(ctx context.Context, tokenHash []byte, verified User, rehash string, idleExp, absExp time.Time, ip, userAgent string) (User, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx)

	var current User
	err = tx.QueryRow(ctx, `
		SELECT id::text, email, password_hash, display_name, role, disabled_at IS NOT NULL
		FROM users WHERE id = $1::uuid FOR UPDATE`, verified.ID).
		Scan(&current.ID, &current.Email, &current.PasswordHash, &current.DisplayName, &current.Role, &current.Disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	if current.Disabled || current.PasswordHash != verified.PasswordHash {
		return User{}, ErrNotFound
	}
	if rehash != "" {
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1::uuid`, current.ID, rehash); err != nil {
			return User{}, err
		}
	}
	const q = `
		INSERT INTO sessions (token_hash, user_id, idle_expires_at, absolute_expires_at, ip, user_agent)
		VALUES ($1, $2::uuid, $3, $4, nullif($5, '')::inet, nullif($6, '')::text)`
	if _, err := tx.Exec(ctx, q, tokenHash, current.ID, idleExp, absExp, ip, userAgent); err != nil {
		return User{}, err
	}
	return current, tx.Commit(ctx)
}

func (r *Repo) SessionUser(ctx context.Context, tokenHash []byte) (*authn.Principal, time.Time, time.Time, error) {
	const q = `
		SELECT u.id::text, u.email, u.display_name, u.role, s.idle_expires_at, s.absolute_expires_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.idle_expires_at > now()
		  AND s.absolute_expires_at > now()
		  AND u.disabled_at IS NULL`
	var p authn.Principal
	var idleExp, absoluteExp time.Time
	err := r.pool.QueryRow(ctx, q, tokenHash).
		Scan(&p.UserID, &p.Email, &p.DisplayName, &p.Role, &idleExp, &absoluteExp)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, time.Time{}, time.Time{}, ErrNotFound
	}
	if err != nil {
		return nil, time.Time{}, time.Time{}, err
	}
	return &p, idleExp, absoluteExp, nil
}

// TouchSession 续期时用 LEAST 保证滑动窗口永远撞不破绝对上限。
func (r *Repo) TouchSession(ctx context.Context, tokenHash []byte, idleExp, renewBefore time.Time) (time.Time, error) {
	const q = `
		UPDATE sessions
		SET last_seen_at = now(), idle_expires_at = LEAST($2, absolute_expires_at)
		WHERE token_hash = $1 AND revoked_at IS NULL
		  AND idle_expires_at > now()
		  AND absolute_expires_at > now()
		  AND idle_expires_at < LEAST($2, absolute_expires_at)
		  AND idle_expires_at < $3
		  AND EXISTS (SELECT 1 FROM users WHERE id = sessions.user_id AND disabled_at IS NULL)
		RETURNING idle_expires_at`
	var renewed time.Time
	err := r.pool.QueryRow(ctx, q, tokenHash, idleExp, renewBefore).Scan(&renewed)
	if errors.Is(err, pgx.ErrNoRows) {
		// 另一请求可能已抢先续期。仍有效时不再续发 Cookie。
		_, _, _, err = r.SessionUser(ctx, tokenHash)
	}
	return renewed, err
}

func (r *Repo) DeleteSession(ctx context.Context, tokenHash []byte) error {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM sessions s USING users u
		WHERE s.token_hash = $1 AND u.id = s.user_id AND u.disabled_at IS NULL
		  AND s.revoked_at IS NULL AND s.idle_expires_at > now() AND s.absolute_expires_at > now()`, tokenHash)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (r *Repo) ChangePassword(ctx context.Context, userID, hash string, keepSessions bool) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1::uuid`, userID, hash)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	revoked := 0
	if !keepSessions {
		tag, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1::uuid`, userID)
		if err != nil {
			return 0, err
		}
		revoked = int(tag.RowsAffected())
	}
	return revoked, tx.Commit(ctx)
}

func (r *Repo) CreateUser(ctx context.Context, id, email, hash, displayName, role string) error {
	const q = `
		INSERT INTO users (id, email, password_hash, display_name, role)
		VALUES ($1::uuid, $2, $3, $4, $5)`
	_, err := r.pool.Exec(ctx, q, id, email, hash, displayName, role)
	return err
}

// DeleteUser 会级联删掉该账号的所有会话（sessions.user_id ON DELETE CASCADE）。
func (r *Repo) DeleteUser(ctx context.Context, userID string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM users WHERE id = $1::uuid`, userID)
	return err
}

// DeleteExpiredSessions 删除已过期或已吊销的历史会话。
func (r *Repo) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	const q = `
		DELETE FROM sessions
		WHERE idle_expires_at <= now()
		   OR absolute_expires_at <= now()
		   OR revoked_at IS NOT NULL`
	tag, err := r.pool.Exec(ctx, q)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
