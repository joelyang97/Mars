package todo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound     = errors.New("todo: 未找到")
	ErrDuplicateTag = errors.New("todo: 标签名重复")
	ErrTagLimit     = errors.New("todo: 标签数量超限")
)

type Tag struct {
	ID        string
	Name      string
	Color     string
	ItemCount int
	CreatedAt time.Time
}

type ItemKind string

const (
	KindOnce      ItemKind = "once"
	KindRecurring ItemKind = "recurring"
)

type ItemStatus string

const (
	StatusPending   ItemStatus = "pending"
	StatusCompleted ItemStatus = "completed"
	StatusSkipped   ItemStatus = "skipped"
)

type Item struct {
	ID          string
	UserID      string
	Kind        ItemKind
	Title       string
	Note        string
	DueDate     string // YYYY-MM-DD or ""
	Status      ItemStatus
	CompletedAt *time.Time

	IsActive   bool
	StartDate  string
	ActiveFrom string
	EndDate    string
	Recurrence RecurrenceRule

	Tags      []Tag
	CreatedAt time.Time
	UpdatedAt time.Time
}

type OccurrenceRecord struct {
	ID            string
	ItemID        string
	UserID        string
	ScheduledDate string
	EffectiveDate string
	Status        ItemStatus
	CompletedAt   *time.Time
	TitleSnapshot string
	NoteSnapshot  string
}

type HistoryRecord struct {
	EntryKey          string
	ItemID            string
	Kind              ItemKind
	Title             string
	Note              string
	ScheduledDate     string
	EffectiveDate     string
	Status            ItemStatus
	CompletedAt       time.Time
	RecurrenceSummary string
	Tags              []Tag
}

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (r *Repo) ListTags(ctx context.Context, userID string) ([]Tag, error) {
	const q = `
		SELECT t.id::text, t.name, t.color, t.created_at, COUNT(it.item_id)::int
		FROM todo_tags t
		LEFT JOIN todo_item_tags it ON it.tag_id = t.id
		WHERE t.user_id = $1::uuid
		GROUP BY t.id
		ORDER BY lower(t.name), t.created_at`
	rows, err := r.pool.Query(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := make([]Tag, 0, 8)
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt, &t.ItemCount); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

func (r *Repo) CreateTag(ctx context.Context, userID string, tag Tag, limit int) (Tag, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Tag{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 锁用户行串行化每用户标签上限检查，避免并发超限
	var lockedID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id = $1::uuid FOR UPDATE`, userID).Scan(&lockedID); err != nil {
		return Tag{}, err
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM todo_tags WHERE user_id = $1::uuid`, userID).Scan(&count); err != nil {
		return Tag{}, err
	}
	if count >= limit {
		return Tag{}, ErrTagLimit
	}
	const ins = `
		INSERT INTO todo_tags (id, user_id, name, color)
		VALUES ($1::uuid, $2::uuid, $3, $4)
		RETURNING created_at`
	if err := tx.QueryRow(ctx, ins, tag.ID, userID, tag.Name, tag.Color).Scan(&tag.CreatedAt); err != nil {
		if isUniqueViolation(err) {
			return Tag{}, ErrDuplicateTag
		}
		return Tag{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Tag{}, err
	}
	return tag, nil
}

func (r *Repo) UpdateTag(ctx context.Context, userID, id, name, color string) (Tag, error) {
	const q = `
		UPDATE todo_tags
		SET name = $3, color = $4
		WHERE id = $1::uuid AND user_id = $2::uuid
		RETURNING id::text, name, color, created_at`
	var t Tag
	err := r.pool.QueryRow(ctx, q, id, userID, name, color).Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Tag{}, ErrNotFound
		}
		if isUniqueViolation(err) {
			return Tag{}, ErrDuplicateTag
		}
		return Tag{}, err
	}
	return t, nil
}

func (r *Repo) DeleteTag(ctx context.Context, userID, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM todo_tags WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) VerifyTagIDs(ctx context.Context, userID string, tagIDs []string) ([]Tag, error) {
	if len(tagIDs) == 0 {
		return []Tag{}, nil
	}
	const q = `
		SELECT id::text, name, color, created_at
		FROM todo_tags
		WHERE user_id = $1::uuid AND id = ANY($2::uuid[])
		ORDER BY lower(name)`
	rows, err := r.pool.Query(ctx, q, userID, tagIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Tag, 0, len(tagIDs))
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *Repo) CreateItem(ctx context.Context, item Item, tagIDs []string) (Item, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Item{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const ins = `
		INSERT INTO todo_items (
			id, user_id, kind, title, note,
			due_date, status, completed_at,
			is_active, start_date, active_from, end_date,
			recurrence_type, recurrence_interval, recurrence_weekdays, recurrence_month, recurrence_day
		) VALUES (
			$1::uuid, $2::uuid, $3, $4, $5,
			$6::date, $7, $8,
			$9, $10::date, $11::date, $12::date,
			$13, $14, $15, $16, $17
		)
		RETURNING created_at, updated_at`
	err = tx.QueryRow(ctx, ins,
		item.ID, item.UserID, string(item.Kind), item.Title, item.Note,
		nullableDate(item.DueDate), string(item.Status), item.CompletedAt,
		item.IsActive, nullableDate(item.StartDate), nullableDate(item.ActiveFrom), nullableDate(item.EndDate),
		nullableRecurrenceType(item), nullableInt(item.Recurrence.Interval), toInt16Slice(item.Recurrence.Weekdays),
		nullableInt16(item.Recurrence.Month), nullableInt16(item.Recurrence.Day),
	).Scan(&item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Item{}, err
	}

	for _, tid := range tagIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO todo_item_tags (item_id, tag_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, item.ID, tid); err != nil {
			return Item{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Item{}, err
	}
	return item, nil
}

func (r *Repo) UpdateItem(ctx context.Context, item Item, tagIDs []string, replaceTags bool, clearFuturePendingFrom string) (Item, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Item{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const upd = `
		UPDATE todo_items
		SET title = $3,
			note = $4,
			due_date = $5::date,
			is_active = $6,
			start_date = $7::date,
			active_from = $8::date,
			end_date = $9::date,
			recurrence_type = $10,
			recurrence_interval = $11,
			recurrence_weekdays = $12,
			recurrence_month = $13,
			recurrence_day = $14,
			updated_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid
		RETURNING created_at, updated_at`
	err = tx.QueryRow(ctx, upd,
		item.ID, item.UserID, item.Title, item.Note,
		nullableDate(item.DueDate), item.IsActive,
		nullableDate(item.StartDate), nullableDate(item.ActiveFrom), nullableDate(item.EndDate),
		nullableRecurrenceType(item), nullableInt(item.Recurrence.Interval), toInt16Slice(item.Recurrence.Weekdays),
		nullableInt16(item.Recurrence.Month), nullableInt16(item.Recurrence.Day),
	).Scan(&item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Item{}, ErrNotFound
		}
		return Item{}, err
	}

	if replaceTags {
		if _, err := tx.Exec(ctx, `DELETE FROM todo_item_tags WHERE item_id = $1::uuid`, item.ID); err != nil {
			return Item{}, err
		}
		for _, tid := range tagIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO todo_item_tags (item_id, tag_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, item.ID, tid); err != nil {
				return Item{}, err
			}
		}
	}

	if clearFuturePendingFrom != "" {
		const delPending = `
			DELETE FROM todo_occurrences
			WHERE item_id = $1::uuid AND user_id = $2::uuid AND status = 'pending' AND scheduled_date >= $3::date`
		if _, err := tx.Exec(ctx, delPending, item.ID, item.UserID, clearFuturePendingFrom); err != nil {
			return Item{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Item{}, err
	}
	return item, nil
}

func (r *Repo) DeleteItem(ctx context.Context, userID, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM todo_items WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) GetItem(ctx context.Context, userID, id string) (Item, error) {
	const q = `
		SELECT
			id::text, user_id::text, kind, title, note,
			COALESCE(due_date::text, ''), status, completed_at,
			is_active, COALESCE(start_date::text, ''), COALESCE(active_from::text, ''), COALESCE(end_date::text, ''),
			COALESCE(recurrence_type, ''), COALESCE(recurrence_interval, 0), recurrence_weekdays,
			COALESCE(recurrence_month, 0), COALESCE(recurrence_day, 0),
			created_at, updated_at
		FROM todo_items
		WHERE id = $1::uuid AND user_id = $2::uuid`
	item, err := scanItem(r.pool.QueryRow(ctx, q, id, userID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Item{}, ErrNotFound
		}
		return Item{}, err
	}
	tagsByItem, err := r.loadTagsForItems(ctx, []string{item.ID})
	if err != nil {
		return Item{}, err
	}
	item.Tags = tagsByItem[item.ID]
	if item.Tags == nil {
		item.Tags = []Tag{}
	}
	return item, nil
}

func (r *Repo) ListItems(ctx context.Context, userID string) ([]Item, error) {
	const q = `
		SELECT
			id::text, user_id::text, kind, title, note,
			COALESCE(due_date::text, ''), status, completed_at,
			is_active, COALESCE(start_date::text, ''), COALESCE(active_from::text, ''), COALESCE(end_date::text, ''),
			COALESCE(recurrence_type, ''), COALESCE(recurrence_interval, 0), recurrence_weekdays,
			COALESCE(recurrence_month, 0), COALESCE(recurrence_day, 0),
			created_at, updated_at
		FROM todo_items
		WHERE user_id = $1::uuid
		ORDER BY created_at ASC`
	rows, err := r.pool.Query(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Item, 0, 16)
	ids := make([]string, 0, 16)
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		ids = append(ids, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	tagsByItem, err := r.loadTagsForItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range items {
		tags := tagsByItem[items[i].ID]
		if tags == nil {
			tags = []Tag{}
		}
		items[i].Tags = tags
	}
	return items, nil
}

func (r *Repo) SetOnceStatus(ctx context.Context, userID, id string, status ItemStatus, completedAt *time.Time) error {
	const q = `
		UPDATE todo_items
		SET status = $3, completed_at = $4, updated_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid AND kind = 'once'`
	tag, err := r.pool.Exec(ctx, q, id, userID, string(status), completedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) ListOccurrencesForUser(ctx context.Context, userID string) ([]OccurrenceRecord, error) {
	const q = `
		SELECT
			id::text, item_id::text, user_id::text,
			scheduled_date::text, effective_date::text,
			status, completed_at, title_snapshot, note_snapshot
		FROM todo_occurrences
		WHERE user_id = $1::uuid
		ORDER BY effective_date ASC, scheduled_date ASC`
	rows, err := r.pool.Query(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]OccurrenceRecord, 0, 16)
	for rows.Next() {
		var rec OccurrenceRecord
		var status string
		if err := rows.Scan(
			&rec.ID, &rec.ItemID, &rec.UserID,
			&rec.ScheduledDate, &rec.EffectiveDate,
			&status, &rec.CompletedAt, &rec.TitleSnapshot, &rec.NoteSnapshot,
		); err != nil {
			return nil, err
		}
		rec.Status = ItemStatus(status)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repo) GetOccurrence(ctx context.Context, userID, itemID, scheduledDate string) (OccurrenceRecord, error) {
	const q = `
		SELECT
			id::text, item_id::text, user_id::text,
			scheduled_date::text, effective_date::text,
			status, completed_at, title_snapshot, note_snapshot
		FROM todo_occurrences
		WHERE user_id = $1::uuid AND item_id = $2::uuid AND scheduled_date = $3::date`
	var rec OccurrenceRecord
	var status string
	err := r.pool.QueryRow(ctx, q, userID, itemID, scheduledDate).Scan(
		&rec.ID, &rec.ItemID, &rec.UserID,
		&rec.ScheduledDate, &rec.EffectiveDate,
		&status, &rec.CompletedAt, &rec.TitleSnapshot, &rec.NoteSnapshot,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return OccurrenceRecord{}, ErrNotFound
		}
		return OccurrenceRecord{}, err
	}
	rec.Status = ItemStatus(status)
	return rec, nil
}

func (r *Repo) UpsertOccurrence(ctx context.Context, rec OccurrenceRecord) error {
	const q = `
		INSERT INTO todo_occurrences (
			id, item_id, user_id, scheduled_date, effective_date,
			status, completed_at, title_snapshot, note_snapshot
		) VALUES (
			$1::uuid, $2::uuid, $3::uuid, $4::date, $5::date,
			$6, $7, $8, $9
		)
		ON CONFLICT (item_id, scheduled_date) DO UPDATE
		SET effective_date = EXCLUDED.effective_date,
			status = EXCLUDED.status,
			completed_at = EXCLUDED.completed_at,
			title_snapshot = EXCLUDED.title_snapshot,
			note_snapshot = EXCLUDED.note_snapshot,
			updated_at = now()`
	_, err := r.pool.Exec(ctx, q,
		rec.ID, rec.ItemID, rec.UserID, rec.ScheduledDate, rec.EffectiveDate,
		string(rec.Status), rec.CompletedAt, rec.TitleSnapshot, rec.NoteSnapshot,
	)
	return err
}

func (r *Repo) DeleteOccurrence(ctx context.Context, userID, itemID, scheduledDate string) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM todo_occurrences WHERE user_id = $1::uuid AND item_id = $2::uuid AND scheduled_date = $3::date`,
		userID, itemID, scheduledDate,
	)
	return err
}

func (r *Repo) BatchSkipOccurrences(ctx context.Context, recs []OccurrenceRecord) (int, error) {
	if len(recs) == 0 {
		return 0, nil
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const q = `
		INSERT INTO todo_occurrences (
			id, item_id, user_id, scheduled_date, effective_date,
			status, completed_at, title_snapshot, note_snapshot
		) VALUES (
			$1::uuid, $2::uuid, $3::uuid, $4::date, $5::date,
			'skipped', $6, $7, $8
		)
		ON CONFLICT (item_id, scheduled_date) DO UPDATE
		SET status = 'skipped',
			completed_at = EXCLUDED.completed_at,
			title_snapshot = EXCLUDED.title_snapshot,
			note_snapshot = EXCLUDED.note_snapshot,
			updated_at = now()
		WHERE todo_occurrences.status = 'pending'`
	skipped := 0
	for _, rec := range recs {
		tag, err := tx.Exec(ctx, q,
			rec.ID, rec.ItemID, rec.UserID, rec.ScheduledDate, rec.EffectiveDate,
			rec.CompletedAt, rec.TitleSnapshot, rec.NoteSnapshot,
		)
		if err != nil {
			return 0, err
		}
		skipped += int(tag.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return skipped, nil
}

func (r *Repo) loadTagsForItems(ctx context.Context, itemIDs []string) (map[string][]Tag, error) {
	result := make(map[string][]Tag, len(itemIDs))
	if len(itemIDs) == 0 {
		return result, nil
	}
	const q = `
		SELECT it.item_id::text, t.id::text, t.name, t.color, t.created_at
		FROM todo_item_tags it
		JOIN todo_tags t ON t.id = it.tag_id
		WHERE it.item_id = ANY($1::uuid[])
		ORDER BY lower(t.name)`
	rows, err := r.pool.Query(ctx, q, itemIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var itemID string
		var t Tag
		if err := rows.Scan(&itemID, &t.ID, &t.Name, &t.Color, &t.CreatedAt); err != nil {
			return nil, err
		}
		result[itemID] = append(result[itemID], t)
	}
	return result, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanItem(row rowScanner) (Item, error) {
	var item Item
	var kind, status, recType string
	var weekdays []int16
	var recMonth, recDay int16
	err := row.Scan(
		&item.ID, &item.UserID, &kind, &item.Title, &item.Note,
		&item.DueDate, &status, &item.CompletedAt,
		&item.IsActive, &item.StartDate, &item.ActiveFrom, &item.EndDate,
		&recType, &item.Recurrence.Interval, &weekdays,
		&recMonth, &recDay,
		&item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return Item{}, err
	}
	item.Kind = ItemKind(kind)
	item.Status = ItemStatus(status)
	item.Recurrence.Type = RecurrenceType(recType)
	item.Recurrence.Month = int(recMonth)
	item.Recurrence.Day = int(recDay)
	if len(weekdays) > 0 {
		item.Recurrence.Weekdays = make([]int, len(weekdays))
		for i, w := range weekdays {
			item.Recurrence.Weekdays[i] = int(w)
		}
	}
	return item, nil
}

func nullableDate(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullableRecurrenceType(item Item) any {
	if item.Kind != KindRecurring {
		return nil
	}
	return string(item.Recurrence.Type)
}

func nullableInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullableInt16(v int) any {
	if v == 0 {
		return nil
	}
	return int16(v)
}

func toInt16Slice(vals []int) []int16 {
	if len(vals) == 0 {
		return nil
	}
	out := make([]int16, len(vals))
	for i, v := range vals {
		out[i] = int16(v)
	}
	return out
}
