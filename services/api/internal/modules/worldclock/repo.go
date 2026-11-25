package worldclock

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound  = errors.New("worldclock: 未找到")
	ErrDuplicate = errors.New("worldclock: 已存在")
	ErrLimit     = errors.New("worldclock: 数量上限")
)

type Zone struct {
	ID       string
	Timezone string
}

type Repo struct{ pool *pgxpool.Pool }

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// SQL 只碰 world_clock_zones：模块边界就是表边界。
func (r *Repo) Zones(ctx context.Context, userID string) ([]Zone, error) {
	const q = `
		SELECT id::text, timezone
		FROM world_clock_zones
		WHERE user_id = $1::uuid
		ORDER BY created_at, id`
	rows, err := r.pool.Query(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	zones := make([]Zone, 0, 8)
	for rows.Next() {
		var zone Zone
		if err := rows.Scan(&zone.ID, &zone.Timezone); err != nil {
			return nil, err
		}
		zones = append(zones, zone)
	}
	return zones, rows.Err()
}

func (r *Repo) CreateZone(ctx context.Context, zone Zone, userID string, limit int) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "mars:worldclock:"+userID); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM world_clock_zones WHERE user_id = $1::uuid`, userID).Scan(&count); err != nil {
		return err
	}
	if count >= limit {
		return ErrLimit
	}
	const q = `
		INSERT INTO world_clock_zones (id, user_id, timezone)
		VALUES ($1::uuid, $2::uuid, $3)`
	_, err = tx.Exec(ctx, q, zone.ID, userID, zone.Timezone)
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repo) DeleteZone(ctx context.Context, userID, id string) error {
	const q = `DELETE FROM world_clock_zones WHERE id = $1::uuid AND user_id = $2::uuid`
	tag, err := r.pool.Exec(ctx, q, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
