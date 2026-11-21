package calendar

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("calendar: 未找到")

// Event 是 calendar_events 的一行。Date 保持 "YYYY-MM-DD" 字符串，
// 避免 date 列在扫描时被拍成一个带时区的时刻。
type Event struct {
	ID    string
	Date  string
	Title string
	Note  string
}

type Repo struct{ pool *pgxpool.Pool }

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// SQL 只碰 calendar_events：模块边界就是表边界。
func (r *Repo) EventsBetween(ctx context.Context, userID, from, to string) ([]Event, error) {
	const q = `
		SELECT id::text, event_date::text, title, note
		FROM calendar_events
		WHERE user_id = $1::uuid AND event_date BETWEEN $2::date AND $3::date
		ORDER BY event_date, created_at`
	rows, err := r.pool.Query(ctx, q, userID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := make([]Event, 0, 16)
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Date, &e.Title, &e.Note); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func (r *Repo) CreateEvent(ctx context.Context, e Event, userID string) error {
	const q = `
		INSERT INTO calendar_events (id, user_id, title, note, event_date)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5::date)`
	_, err := r.pool.Exec(ctx, q, e.ID, userID, e.Title, e.Note, e.Date)
	return err
}

func (r *Repo) DeleteEvent(ctx context.Context, userID, id string) error {
	const q = `DELETE FROM calendar_events WHERE id = $1::uuid AND user_id = $2::uuid`
	tag, err := r.pool.Exec(ctx, q, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
