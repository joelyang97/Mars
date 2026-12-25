package rss

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound  = errors.New("rss: 未找到")
	ErrDuplicate = errors.New("rss: 已存在")
	ErrLimit     = errors.New("rss: 数量上限")
)

// Feed 是 rss_feeds 的一行；ItemCount 由 rss_items 聚合而来。
type Feed struct {
	ID            string
	URL           string
	Title         string
	LastFetchedAt *time.Time
	LastError     string
	ItemCount     int
}

// Item 是 rss_items 的一行，附带所属订阅源的标题。
type Item struct {
	ID          string
	FeedID      string
	FeedTitle   string
	GUID        string
	Title       string
	Summary     string
	Link        string
	PublishedAt time.Time
}

type Repo struct{ pool *pgxpool.Pool }

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

const feedSelectBase = `
	SELECT f.id::text, f.url, f.title, f.last_fetched_at, f.last_error,
	       (SELECT count(*) FROM rss_items i WHERE i.feed_id = f.id)
	FROM rss_feeds f`

// SQL 只碰 rss_feeds / rss_items：模块边界就是表边界。
func (r *Repo) Feeds(ctx context.Context) ([]Feed, error) {
	rows, err := r.pool.Query(ctx, feedSelectBase+" ORDER BY f.created_at, f.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	feeds := make([]Feed, 0, 8)
	for rows.Next() {
		var f Feed
		if err := rows.Scan(&f.ID, &f.URL, &f.Title, &f.LastFetchedAt, &f.LastError, &f.ItemCount); err != nil {
			return nil, err
		}
		feeds = append(feeds, f)
	}
	return feeds, rows.Err()
}

func (r *Repo) FeedByID(ctx context.Context, id string) (Feed, error) {
	return r.oneFeed(ctx, feedSelectBase+" WHERE f.id = $1::uuid", id)
}

func (r *Repo) FeedByURL(ctx context.Context, feedURL string) (Feed, error) {
	return r.oneFeed(ctx, feedSelectBase+" WHERE f.url = $1", feedURL)
}

func (r *Repo) oneFeed(ctx context.Context, q string, arg any) (Feed, error) {
	var f Feed
	err := r.pool.QueryRow(ctx, q, arg).
		Scan(&f.ID, &f.URL, &f.Title, &f.LastFetchedAt, &f.LastError, &f.ItemCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return Feed{}, ErrNotFound
	}
	if err != nil {
		return Feed{}, err
	}
	return f, nil
}

func (r *Repo) CreateFeed(ctx context.Context, f Feed, limit int) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `LOCK TABLE rss_feeds IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rss_feeds WHERE url = $1)`, f.URL).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrDuplicate
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM rss_feeds`).Scan(&count); err != nil {
		return err
	}
	if count >= limit {
		return ErrLimit
	}
	_, err = tx.Exec(ctx, `INSERT INTO rss_feeds (id, url) VALUES ($1::uuid, $2)`, f.ID, f.URL)
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repo) DeleteFeed(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM rss_feeds WHERE id = $1::uuid`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) UpdateFeedFetch(ctx context.Context, id, title string, fetchedAt time.Time, lastErr string) error {
	const q = `
		UPDATE rss_feeds
		SET title = $2, last_fetched_at = $3, last_error = $4
		WHERE id = $1::uuid`
	_, err := r.pool.Exec(ctx, q, id, title, fetchedAt, lastErr)
	return err
}

func (r *Repo) SaveFetch(ctx context.Context, feed Feed, items []Item, fetchedAt time.Time, keep int) (int, int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx)
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM rss_feeds WHERE id = $1::uuid FOR UPDATE`, feed.ID).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, 0, ErrNotFound
		}
		return 0, 0, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, guid, published_at FROM rss_items
		WHERE feed_id = $1::uuid
		ORDER BY published_at DESC, created_at DESC, id`, feed.ID)
	if err != nil {
		return 0, 0, err
	}
	existing := make([]Item, 0, keep)
	for rows.Next() {
		var item Item
		if err := rows.Scan(&item.ID, &item.GUID, &item.PublishedAt); err != nil {
			rows.Close()
			return 0, 0, err
		}
		existing = append(existing, item)
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	rows.Close()
	insert, drop, total := retentionPlan(existing, items, keep)
	if len(insert) > 0 {
		var batch pgx.Batch
		for _, item := range insert {
			batch.Queue(`INSERT INTO rss_items (id, feed_id, guid, title, summary, link, published_at)
				VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7)`,
				item.ID, feed.ID, item.GUID, item.Title, item.Summary, item.Link, item.PublishedAt)
		}
		if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
			return 0, 0, err
		}
	}
	if len(drop) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM rss_items WHERE id = ANY($1::uuid[]) AND feed_id = $2::uuid`, drop, feed.ID); err != nil {
			return 0, 0, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE rss_feeds SET title = $2, last_fetched_at = $3, last_error = ''
		WHERE id = $1::uuid`, feed.ID, feed.Title, fetchedAt); err != nil {
		return 0, 0, err
	}
	return len(insert), total, tx.Commit(ctx)
}

const itemsSelectBase = `
	SELECT i.id::text, i.feed_id::text, f.title, i.title, i.summary, i.link, i.published_at
	FROM rss_items i
	JOIN rss_feeds f ON f.id = i.feed_id`

const itemsOrderLimit = ` ORDER BY i.published_at DESC, i.created_at DESC, i.id LIMIT `

func (r *Repo) Items(ctx context.Context, limit int, feedID string) ([]Item, int, error) {
	var (
		rows  pgx.Rows
		err   error
		total int
		where string
	)
	if feedID == "" {
		rows, err = r.pool.Query(ctx, itemsSelectBase+itemsOrderLimit+"$1", limit)
	} else {
		where = " WHERE i.feed_id = $1::uuid"
		rows, err = r.pool.Query(ctx, itemsSelectBase+where+itemsOrderLimit+"$2", feedID, limit)
	}
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]Item, 0, limit)
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.FeedID, &it.FeedTitle, &it.Title, &it.Summary, &it.Link, &it.PublishedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	countQuery := "SELECT count(*) FROM rss_items i" + where
	if feedID == "" {
		err = r.pool.QueryRow(ctx, countQuery).Scan(&total)
	} else {
		err = r.pool.QueryRow(ctx, countQuery, feedID).Scan(&total)
	}
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
