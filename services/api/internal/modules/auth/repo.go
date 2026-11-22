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

func (r *Repo) CreateSession(ctx context.Context, tokenHash []byte, userID string, idleExp, absExp time.Time, ip, userAgent string) error {
	const q = `
		INSERT INTO sessions (token_hash, user_id, idle_expires_at, absolute_expires_at, ip, user_agent)
		VALUES ($1, $2::uuid, $3, $4, nullif($5, '')::inet, nullif($6, '')::text)`
	_, err := r.pool.Exec(ctx, q, tokenHash, userID, idleExp, absExp, ip, userAgent)
	return err
}

func (r *Repo) SessionUser(ctx context.Context, tokenHash []byte) (*authn.Principal, time.Time, error) {
	const q = `
		SELECT u.id::text, u.email, u.display_name, u.role, s.idle_expires_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.idle_expires_at > now()
		  AND s.absolute_expires_at > now()
		  AND u.disabled_at IS NULL`
	var p authn.Principal
	var idleExp time.Time
	err := r.pool.QueryRow(ctx, q, tokenHash).
		Scan(&p.UserID, &p.Email, &p.DisplayName, &p.Role, &idleExp)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, time.Time{}, ErrNotFound
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	return &p, idleExp, nil
}

// TouchSession 续期时用 LEAST 保证滑动窗口永远撞不破绝对上限。
func (r *Repo) TouchSession(ctx context.Context, tokenHash []byte, idleExp time.Time) (time.Time, error) {
	const q = `
		UPDATE sessions
		SET last_seen_at = now(), idle_expires_at = LEAST($2, absolute_expires_at)
		WHERE token_hash = $1 AND revoked_at IS NULL
		RETURNING idle_expires_at`
	var renewed time.Time
	err := r.pool.QueryRow(ctx, q, tokenHash, idleExp).Scan(&renewed)
	return renewed, err
}

func (r *Repo) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}

func (r *Repo) UpdatePasswordHash(ctx context.Context, userID, hash string) error {
	_, err := r.pool.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1::uuid`, userID, hash)
	return err
}

func (r *Repo) CreateUser(ctx context.Context, id, email, hash, displayName, role string) error {
	const q = `
		INSERT INTO users (id, email, password_hash, display_name, role)
		VALUES ($1::uuid, $2, $3, $4, $5)`
	_, err := r.pool.Exec(ctx, q, id, email, hash, displayName, role)
	return err
}

// DeleteUserSessions 吊销该账号的全部会话。改密后必须调用：
// 密码重置通常意味着「怀疑账号已被接管」，留着旧会话等于没改。
func (r *Repo) DeleteUserSessions(ctx context.Context, userID string) (int, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1::uuid`, userID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// DeleteUser 会级联删掉该账号的所有会话（sessions.user_id ON DELETE CASCADE）。
func (r *Repo) DeleteUser(ctx context.Context, userID string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM users WHERE id = $1::uuid`, userID)
	return err
}

func (r *Repo) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}
