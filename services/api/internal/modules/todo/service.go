package todo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
)

const (
	maxTitleRune        = 100
	maxNoteRune         = 500
	maxTagNameRune      = 24
	maxTagsPerUser      = 50
	maxTagsPerItem      = 10
	maxOccSpanDays      = 62
	defaultUpcoming     = 30
	maxUpcomingDays     = 90
	defaultHistLimit    = 50
	maxHistLimit        = 200
	defaultPreviewCount = 4
	maxPreviewCount     = 20
)

var siteLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

type Service struct {
	repo *Repo
	now  func() time.Time
}

func NewService(repo *Repo) *Service {
	return &Service{
		repo: repo,
		now:  func() time.Time { return time.Now().In(siteLocation) },
	}
}

func (s *Service) todayStr() string {
	return s.now().In(siteLocation).Format(dateLayout)
}

// --- Input / Output DTOs ---

type TagInput struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type RecurrenceInput struct {
	Type       string `json:"type"`
	Interval   int    `json:"interval,omitempty"`
	Weekdays   []int  `json:"weekdays,omitempty"`
	Month      int    `json:"month,omitempty"`
	DayOfMonth int    `json:"dayOfMonth,omitempty"`
	LunarMonth int    `json:"lunarMonth,omitempty"`
	LunarDay   int    `json:"lunarDay,omitempty"`
}

type CreateItemInput struct {
	Kind       string           `json:"kind"`
	Title      string           `json:"title"`
	Note       string           `json:"note"`
	DueDate    *string          `json:"dueDate"`
	TagIDs     []string         `json:"tagIds"`
	StartDate  *string          `json:"startDate"`
	EndDate    *string          `json:"endDate"`
	Recurrence *RecurrenceInput `json:"recurrence"`
}

type UpdateItemInput struct {
	Title      *string          `json:"title"`
	Note       *string          `json:"note"`
	DueDate    *string          `json:"dueDate"`
	ClearDue   bool             `json:"clearDueDate"`
	TagIDs     *[]string        `json:"tagIds"`
	IsActive   *bool            `json:"isActive"`
	StartDate  *string          `json:"startDate"`
	EndDate    *string          `json:"endDate"`
	ClearEnd   bool             `json:"clearEndDate"`
	Recurrence *RecurrenceInput `json:"recurrence"`
}

type RescheduleInput struct {
	EffectiveDate string `json:"effectiveDate"`
}

type SkipAllOverdueInput struct {
	ItemID string `json:"itemId"`
}

type PreviewRecurrenceInput struct {
	Recurrence *RecurrenceInput `json:"recurrence"`
	StartDate  *string          `json:"startDate"`
	ActiveFrom *string          `json:"activeFrom"`
	EndDate    *string          `json:"endDate"`
	Count      int              `json:"count"`
}

type RecurrencePreview struct {
	Dates             []string
	RecurrenceSummary string
}

type Entry struct {
	EntryKey          string
	ItemID            string
	Kind              ItemKind
	Title             string
	Note              string
	ScheduledDate     string
	EffectiveDate     string
	IsRescheduled     bool
	Status            ItemStatus
	CompletedAt       *time.Time
	RecurrenceSummary string
	Tags              []Tag
}

type BoardView struct {
	Today      string
	Overdue    []Entry
	TodayItems []Entry
	Upcoming   []Entry
	Undated    []Entry
}

type RecurringRuleView struct {
	Item              Item
	RecurrenceSummary string
	NextDate          string
	OverdueCount      int
}

type BoardQuery struct {
	UpcomingDays int
	TagID        string
	Query        string
}

type HistoryPage struct {
	Items []HistoryRecord
	Total int
}

func (s *Service) PreviewRecurrence(in PreviewRecurrenceInput) (RecurrencePreview, error) {
	if in.Recurrence == nil {
		return RecurrencePreview{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "周期待办必须配置 recurrence")
	}
	rule, err := parseRecurrenceInput(*in.Recurrence)
	if err != nil {
		return RecurrencePreview{}, err
	}
	startDate := s.todayStr()
	if in.StartDate != nil && strings.TrimSpace(*in.StartDate) != "" {
		d, err := validateDateStr(*in.StartDate, "startDate")
		if err != nil {
			return RecurrencePreview{}, err
		}
		startDate = d
	}
	activeFrom := ""
	if in.ActiveFrom != nil && strings.TrimSpace(*in.ActiveFrom) != "" {
		d, err := validateDateStr(*in.ActiveFrom, "activeFrom")
		if err != nil {
			return RecurrencePreview{}, err
		}
		activeFrom = d
	}
	endDate := ""
	if in.EndDate != nil && strings.TrimSpace(*in.EndDate) != "" {
		d, err := validateDateStr(*in.EndDate, "endDate")
		if err != nil {
			return RecurrencePreview{}, err
		}
		if d < startDate {
			return RecurrencePreview{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "结束日期不能早于开始日期")
		}
		endDate = d
	}
	if in.Count < 0 {
		return RecurrencePreview{}, errs.New(errs.CodeValidation, http.StatusBadRequest, fmt.Sprintf("count 必须在 1–%d 之间", maxPreviewCount))
	}
	count := in.Count
	if count == 0 {
		count = defaultPreviewCount
	}
	if count > maxPreviewCount {
		count = maxPreviewCount
	}

	dates, err := PreviewOccurrences(ScheduleSpec{
		Rule:       rule,
		StartDate:  startDate,
		ActiveFrom: activeFrom,
		EndDate:    endDate,
	}, count)
	if err != nil {
		return RecurrencePreview{}, errs.New(errs.CodeValidation, http.StatusBadRequest, err.Error())
	}
	return RecurrencePreview{
		Dates:             dates,
		RecurrenceSummary: FormatRecurrenceSummary(rule),
	}, nil
}

// --- Tag methods ---

func (s *Service) ListTags(ctx context.Context, userID string) ([]Tag, error) {
	tags, err := s.repo.ListTags(ctx, userID)
	if err != nil {
		return nil, errs.Internal(fmt.Errorf("查询标签: %w", err))
	}
	return tags, nil
}

func (s *Service) CreateTag(ctx context.Context, userID string, in TagInput) (Tag, error) {
	name, color, err := validateTagInput(in)
	if err != nil {
		return Tag{}, err
	}
	tag, err := s.repo.CreateTag(ctx, userID, Tag{
		ID:    uuid.NewString(),
		Name:  name,
		Color: color,
	}, maxTagsPerUser)
	if err != nil {
		if errors.Is(err, ErrDuplicateTag) {
			return Tag{}, errs.New(errs.CodeConflict, http.StatusConflict, "已存在同名标签")
		}
		if errors.Is(err, ErrTagLimit) {
			return Tag{}, errs.New(errs.CodeConflict, http.StatusConflict, fmt.Sprintf("标签数量已达上限（%d 个）", maxTagsPerUser))
		}
		return Tag{}, errs.Internal(fmt.Errorf("创建标签: %w", err))
	}
	return tag, nil
}

func (s *Service) UpdateTag(ctx context.Context, userID, id string, in TagInput) (Tag, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Tag{}, errs.New(errs.CodeNotFound, http.StatusNotFound, "标签不存在")
	}
	name, color, err := validateTagInput(in)
	if err != nil {
		return Tag{}, err
	}
	tag, err := s.repo.UpdateTag(ctx, userID, id, name, color)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Tag{}, errs.New(errs.CodeNotFound, http.StatusNotFound, "标签不存在")
		}
		if errors.Is(err, ErrDuplicateTag) {
			return Tag{}, errs.New(errs.CodeConflict, http.StatusConflict, "已存在同名标签")
		}
		return Tag{}, errs.Internal(fmt.Errorf("更新标签: %w", err))
	}
	return tag, nil
}

func (s *Service) DeleteTag(ctx context.Context, userID, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return errs.New(errs.CodeNotFound, http.StatusNotFound, "标签不存在")
	}
	if err := s.repo.DeleteTag(ctx, userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return errs.New(errs.CodeNotFound, http.StatusNotFound, "标签不存在")
		}
		return errs.Internal(fmt.Errorf("删除标签: %w", err))
	}
	return nil
}

// --- Item CRUD ---

func (s *Service) CreateItem(ctx context.Context, userID string, in CreateItemInput) (Item, error) {
	title, note, err := validateTitleNote(in.Title, in.Note)
	if err != nil {
		return Item{}, err
	}
	kind := ItemKind(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = KindOnce
	}
	if kind != KindOnce && kind != KindRecurring {
		return Item{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "kind 必须是 once 或 recurring")
	}

	tagIDs, tags, err := s.resolveTagIDs(ctx, userID, in.TagIDs)
	if err != nil {
		return Item{}, err
	}

	item := Item{
		ID:       uuid.NewString(),
		UserID:   userID,
		Kind:     kind,
		Title:    title,
		Note:     note,
		Status:   StatusPending,
		IsActive: true,
		Tags:     tags,
	}

	if kind == KindOnce {
		if in.DueDate != nil && strings.TrimSpace(*in.DueDate) != "" {
			d, err := validateDateStr(*in.DueDate, "dueDate")
			if err != nil {
				return Item{}, err
			}
			item.DueDate = d
		}
	} else {
		if in.Recurrence == nil {
			return Item{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "周期待办必须配置 recurrence")
		}
		rule, err := parseRecurrenceInput(*in.Recurrence)
		if err != nil {
			return Item{}, err
		}
		startDate := s.todayStr()
		if in.StartDate != nil && strings.TrimSpace(*in.StartDate) != "" {
			d, err := validateDateStr(*in.StartDate, "startDate")
			if err != nil {
				return Item{}, err
			}
			startDate = d
		}
		endDate := ""
		if in.EndDate != nil && strings.TrimSpace(*in.EndDate) != "" {
			d, err := validateDateStr(*in.EndDate, "endDate")
			if err != nil {
				return Item{}, err
			}
			if d < startDate {
				return Item{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "结束日期不能早于开始日期")
			}
			endDate = d
		}
		item.StartDate = startDate
		item.ActiveFrom = startDate
		item.EndDate = endDate
		item.Recurrence = rule
	}

	created, err := s.repo.CreateItem(ctx, item, tagIDs)
	if err != nil {
		return Item{}, errs.Internal(fmt.Errorf("创建待办: %w", err))
	}
	created.Tags = tags
	return created, nil
}

func (s *Service) UpdateItem(ctx context.Context, userID, id string, in UpdateItemInput) (Item, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Item{}, errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
	}
	existing, err := s.repo.GetItem(ctx, userID, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
		}
		return Item{}, errs.Internal(fmt.Errorf("查询待办: %w", err))
	}

	next := existing
	if in.Title != nil {
		next.Title = *in.Title
	}
	if in.Note != nil {
		next.Note = *in.Note
	}
	title, note, err := validateTitleNote(next.Title, next.Note)
	if err != nil {
		return Item{}, err
	}
	next.Title = title
	next.Note = note

	replaceTags := false
	var tagIDs []string
	if in.TagIDs != nil {
		replaceTags = true
		var resolved []Tag
		tagIDs, resolved, err = s.resolveTagIDs(ctx, userID, *in.TagIDs)
		if err != nil {
			return Item{}, err
		}
		next.Tags = resolved
	}

	clearFuturePendingFrom := ""
	today := s.todayStr()

	if existing.Kind == KindOnce {
		if in.ClearDue {
			next.DueDate = ""
		} else if in.DueDate != nil {
			raw := strings.TrimSpace(*in.DueDate)
			if raw == "" {
				next.DueDate = ""
			} else {
				d, err := validateDateStr(raw, "dueDate")
				if err != nil {
					return Item{}, err
				}
				next.DueDate = d
			}
		}
	} else {
		scheduleChanged := false
		if in.StartDate != nil && strings.TrimSpace(*in.StartDate) != "" {
			d, err := validateDateStr(*in.StartDate, "startDate")
			if err != nil {
				return Item{}, err
			}
			if d != existing.StartDate {
				next.StartDate = d
				next.ActiveFrom = d
				scheduleChanged = true
			}
		}
		if in.ClearEnd {
			if existing.EndDate != "" {
				next.EndDate = ""
				scheduleChanged = true
			}
		} else if in.EndDate != nil {
			raw := strings.TrimSpace(*in.EndDate)
			if raw == "" {
				if existing.EndDate != "" {
					next.EndDate = ""
					scheduleChanged = true
				}
			} else {
				d, err := validateDateStr(raw, "endDate")
				if err != nil {
					return Item{}, err
				}
				if d != existing.EndDate {
					next.EndDate = d
					scheduleChanged = true
				}
			}
		}
		if next.EndDate != "" && next.EndDate < next.StartDate {
			return Item{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "结束日期不能早于开始日期")
		}
		if in.Recurrence != nil {
			rule, err := parseRecurrenceInput(*in.Recurrence)
			if err != nil {
				return Item{}, err
			}
			if !reflect.DeepEqual(rule, existing.Recurrence) {
				next.Recurrence = rule
				scheduleChanged = true
			}
		}
		if in.IsActive != nil && *in.IsActive != existing.IsActive {
			next.IsActive = *in.IsActive
			// 从暂停恢复启用时，将起算点推进到 max(startDate, today)，避免复工瞬间积压大量逾期
			if next.IsActive && today > next.ActiveFrom {
				next.ActiveFrom = today
			}
		}
		if scheduleChanged {
			clearFuturePendingFrom = today
		}
	}

	updated, err := s.repo.UpdateItem(ctx, next, tagIDs, replaceTags, clearFuturePendingFrom)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
		}
		return Item{}, errs.Internal(fmt.Errorf("更新待办: %w", err))
	}
	updated.Tags = next.Tags
	return updated, nil
}

func (s *Service) DeleteItem(ctx context.Context, userID, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
	}
	if err := s.repo.DeleteItem(ctx, userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
		}
		return errs.Internal(fmt.Errorf("删除待办: %w", err))
	}
	return nil
}

// --- Once completion ---

func (s *Service) CompleteOnce(ctx context.Context, userID, id string) error {
	now := s.now().UTC()
	return s.setOnceStatus(ctx, userID, id, StatusCompleted, &now, "完成待办")
}

func (s *Service) UncompleteOnce(ctx context.Context, userID, id string) error {
	return s.setOnceStatus(ctx, userID, id, StatusPending, nil, "取消完成待办")
}

func (s *Service) setOnceStatus(ctx context.Context, userID, id string, status ItemStatus, completedAt *time.Time, action string) error {
	if _, err := uuid.Parse(id); err != nil {
		return errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
	}
	item, err := s.repo.GetItem(ctx, userID, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
		}
		return errs.Internal(fmt.Errorf("查询待办: %w", err))
	}
	if item.Kind != KindOnce {
		return errs.New(errs.CodeConflict, http.StatusConflict, "周期任务请按期次操作")
	}
	if err := s.repo.SetOnceStatus(ctx, userID, id, status, completedAt); err != nil {
		return errs.Internal(fmt.Errorf("%s: %w", action, err))
	}
	return nil
}

// --- Recurring occurrence actions ---

func (s *Service) CompleteOccurrence(ctx context.Context, userID, itemID, scheduledDate string) error {
	return s.closeOccurrence(ctx, userID, itemID, scheduledDate, StatusCompleted, "完成周期实例")
}

func (s *Service) SkipOccurrence(ctx context.Context, userID, itemID, scheduledDate string) error {
	return s.closeOccurrence(ctx, userID, itemID, scheduledDate, StatusSkipped, "跳过周期实例")
}

func (s *Service) closeOccurrence(ctx context.Context, userID, itemID, scheduledDate string, status ItemStatus, action string) error {
	item, sched, existing, err := s.prepareOccurrenceTarget(ctx, userID, itemID, scheduledDate)
	if err != nil {
		return err
	}
	eff := sched
	if existing != nil && existing.EffectiveDate != "" {
		eff = existing.EffectiveDate
	}
	now := s.now().UTC()
	rec := OccurrenceRecord{
		ID:            uuid.NewString(),
		ItemID:        item.ID,
		UserID:        userID,
		ScheduledDate: sched,
		EffectiveDate: eff,
		Status:        status,
		CompletedAt:   &now,
		TitleSnapshot: item.Title,
		NoteSnapshot:  item.Note,
	}
	if err := s.repo.UpsertOccurrence(ctx, rec); err != nil {
		return errs.Internal(fmt.Errorf("%s: %w", action, err))
	}
	return nil
}

func (s *Service) UncompleteOccurrence(ctx context.Context, userID, itemID, scheduledDate string) error {
	item, sched, existing, err := s.prepareOccurrenceTarget(ctx, userID, itemID, scheduledDate)
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}
	// 如果没有单期改期，直接删行恢复为干净的虚拟期次；若改过日期，保留改期日期并将状态退回 pending
	if existing.EffectiveDate == sched {
		if err := s.repo.DeleteOccurrence(ctx, userID, item.ID, sched); err != nil {
			return errs.Internal(fmt.Errorf("恢复周期实例: %w", err))
		}
		return nil
	}
	rec := *existing
	rec.Status = StatusPending
	rec.CompletedAt = nil
	rec.TitleSnapshot = ""
	rec.NoteSnapshot = ""
	if err := s.repo.UpsertOccurrence(ctx, rec); err != nil {
		return errs.Internal(fmt.Errorf("恢复周期实例: %w", err))
	}
	return nil
}

func (s *Service) RescheduleOccurrence(ctx context.Context, userID, itemID, scheduledDate string, in RescheduleInput) error {
	item, sched, existing, err := s.prepareOccurrenceTarget(ctx, userID, itemID, scheduledDate)
	if err != nil {
		return err
	}
	eff, err := validateDateStr(in.EffectiveDate, "effectiveDate")
	if err != nil {
		return err
	}
	// 若改回原日期且状态原本是 pending，直接删行回退为虚拟期
	if eff == sched && (existing == nil || existing.Status == StatusPending) {
		if err := s.repo.DeleteOccurrence(ctx, userID, item.ID, sched); err != nil {
			return errs.Internal(fmt.Errorf("重置改期: %w", err))
		}
		return nil
	}
	rec := OccurrenceRecord{
		ID:            uuid.NewString(),
		ItemID:        item.ID,
		UserID:        userID,
		ScheduledDate: sched,
		EffectiveDate: eff,
		Status:        StatusPending,
	}
	if existing != nil {
		rec.Status = existing.Status
		rec.CompletedAt = existing.CompletedAt
		rec.TitleSnapshot = existing.TitleSnapshot
		rec.NoteSnapshot = existing.NoteSnapshot
	}
	if err := s.repo.UpsertOccurrence(ctx, rec); err != nil {
		return errs.Internal(fmt.Errorf("单期改期: %w", err))
	}
	return nil
}

func (s *Service) SkipAllOverdue(ctx context.Context, userID, itemID string) (int, error) {
	if itemID != "" {
		if _, err := uuid.Parse(itemID); err != nil {
			return 0, errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
		}
	}
	items, err := s.repo.ListItems(ctx, userID)
	if err != nil {
		return 0, errs.Internal(fmt.Errorf("查询待办: %w", err))
	}
	occs, err := s.repo.ListOccurrencesForUser(ctx, userID)
	if err != nil {
		return 0, errs.Internal(fmt.Errorf("查询周期记录: %w", err))
	}
	today := s.todayStr()
	yesterday := mustAddDays(today, -1)
	now := s.now().UTC()
	occByItem := indexOccurrences(occs)

	toSkip := make([]OccurrenceRecord, 0)
	foundTarget := itemID == ""
	for _, item := range items {
		if item.Kind != KindRecurring {
			continue
		}
		if itemID != "" && item.ID != itemID {
			continue
		}
		foundTarget = true
		entries, err := projectRecurringEntries(item, occByItem[item.ID], item.ActiveFrom, yesterday, false)
		if err != nil {
			return 0, errs.Internal(fmt.Errorf("展开周期: %w", err))
		}
		for _, e := range entries {
			if e.Status != StatusPending || e.EffectiveDate >= today {
				continue
			}
			toSkip = append(toSkip, OccurrenceRecord{
				ID:            uuid.NewString(),
				ItemID:        item.ID,
				UserID:        userID,
				ScheduledDate: e.ScheduledDate,
				EffectiveDate: e.EffectiveDate,
				Status:        StatusSkipped,
				CompletedAt:   &now,
				TitleSnapshot: item.Title,
				NoteSnapshot:  item.Note,
			})
		}
	}
	if !foundTarget {
		return 0, errs.New(errs.CodeNotFound, http.StatusNotFound, "周期任务不存在")
	}
	skipped, err := s.repo.BatchSkipOccurrences(ctx, toSkip)
	if err != nil {
		return 0, errs.Internal(fmt.Errorf("批量跳过逾期: %w", err))
	}
	return skipped, nil
}

// --- Read views ---

func (s *Service) Board(ctx context.Context, userID string, q BoardQuery) (BoardView, error) {
	upcomingDays := q.UpcomingDays
	if upcomingDays <= 0 {
		upcomingDays = defaultUpcoming
	}
	if upcomingDays > maxUpcomingDays {
		upcomingDays = maxUpcomingDays
	}
	if q.TagID != "" {
		if _, err := uuid.Parse(q.TagID); err != nil {
			return BoardView{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "tagId 无效")
		}
	}

	items, err := s.repo.ListItems(ctx, userID)
	if err != nil {
		return BoardView{}, errs.Internal(fmt.Errorf("查询待办: %w", err))
	}
	occs, err := s.repo.ListOccurrencesForUser(ctx, userID)
	if err != nil {
		return BoardView{}, errs.Internal(fmt.Errorf("查询周期记录: %w", err))
	}

	today := s.todayStr()
	horizon := mustAddDays(today, upcomingDays)
	occByItem := indexOccurrences(occs)
	keyword := strings.ToLower(strings.TrimSpace(q.Query))

	view := BoardView{
		Today:      today,
		Overdue:    []Entry{},
		TodayItems: []Entry{},
		Upcoming:   []Entry{},
		Undated:    []Entry{},
	}

	for _, item := range items {
		if !matchesFilters(item, q.TagID, keyword) {
			continue
		}
		if item.Kind == KindOnce {
			if item.Status != StatusPending {
				continue
			}
			entry := entryFromOnce(item)
			switch {
			case item.DueDate == "":
				view.Undated = append(view.Undated, entry)
			case item.DueDate < today:
				view.Overdue = append(view.Overdue, entry)
			case item.DueDate == today:
				view.TodayItems = append(view.TodayItems, entry)
			case item.DueDate <= horizon:
				view.Upcoming = append(view.Upcoming, entry)
			}
			continue
		}

		// Recurring item
		entries, err := projectRecurringEntries(item, occByItem[item.ID], item.ActiveFrom, horizon, false)
		if err != nil {
			return BoardView{}, errs.Internal(fmt.Errorf("展开周期: %w", err))
		}
		for _, e := range entries {
			if e.Status != StatusPending {
				continue
			}
			switch {
			case e.EffectiveDate < today:
				view.Overdue = append(view.Overdue, e)
			case e.EffectiveDate == today:
				view.TodayItems = append(view.TodayItems, e)
			case e.EffectiveDate <= horizon:
				view.Upcoming = append(view.Upcoming, e)
			}
		}
	}

	sortEntries(view.Overdue)
	sortEntries(view.TodayItems)
	sortEntries(view.Upcoming)
	sortEntries(view.Undated)
	return view, nil
}

func (s *Service) OccurrencesBetween(ctx context.Context, userID, fromRaw, toRaw string) ([]Entry, error) {
	from, err := validateDateStr(fromRaw, "from")
	if err != nil {
		return nil, err
	}
	to, err := validateDateStr(toRaw, "to")
	if err != nil {
		return nil, err
	}
	if from > to {
		return nil, errs.New(errs.CodeValidation, http.StatusBadRequest, "from 不能晚于 to")
	}
	fT, _ := parseDateUTC(from)
	tT, _ := parseDateUTC(to)
	if int(tT.Sub(fT).Hours()/24) > maxOccSpanDays {
		return nil, errs.New(errs.CodeValidation, http.StatusBadRequest, fmt.Sprintf("查询区间不能超过 %d 天", maxOccSpanDays))
	}

	items, err := s.repo.ListItems(ctx, userID)
	if err != nil {
		return nil, errs.Internal(fmt.Errorf("查询待办: %w", err))
	}
	occs, err := s.repo.ListOccurrencesForUser(ctx, userID)
	if err != nil {
		return nil, errs.Internal(fmt.Errorf("查询周期记录: %w", err))
	}
	occByItem := indexOccurrences(occs)

	out := make([]Entry, 0, 16)
	for _, item := range items {
		if item.Kind == KindOnce {
			if item.DueDate == "" || item.DueDate < from || item.DueDate > to {
				continue
			}
			out = append(out, entryFromOnce(item))
			continue
		}
		entries, err := projectRecurringEntries(item, occByItem[item.ID], from, to, true)
		if err != nil {
			return nil, errs.Internal(fmt.Errorf("展开周期: %w", err))
		}
		for _, e := range entries {
			if e.Status == StatusSkipped {
				continue
			}
			if e.EffectiveDate >= from && e.EffectiveDate <= to {
				out = append(out, e)
			}
		}
	}
	sortEntries(out)
	return out, nil
}

func (s *Service) ListRecurring(ctx context.Context, userID string) ([]RecurringRuleView, error) {
	items, err := s.repo.ListItems(ctx, userID)
	if err != nil {
		return nil, errs.Internal(fmt.Errorf("查询待办: %w", err))
	}
	occs, err := s.repo.ListOccurrencesForUser(ctx, userID)
	if err != nil {
		return nil, errs.Internal(fmt.Errorf("查询周期记录: %w", err))
	}
	today := s.todayStr()
	yesterday := mustAddDays(today, -1)
	occByItem := indexOccurrences(occs)

	out := make([]RecurringRuleView, 0)
	for _, item := range items {
		if item.Kind != KindRecurring {
			continue
		}
		nextDate := ""
		if item.IsActive {
			if nd, ok := NextOccurrence(scheduleSpecFromItem(item), today); ok {
				nextDate = nd
			}
		}
		overdueCount := 0
		entries, err := projectRecurringEntries(item, occByItem[item.ID], item.ActiveFrom, yesterday, false)
		if err != nil {
			return nil, errs.Internal(fmt.Errorf("计算逾期数: %w", err))
		}
		for _, e := range entries {
			if e.Status == StatusPending && e.EffectiveDate < today {
				overdueCount++
			}
		}
		out = append(out, RecurringRuleView{
			Item:              item,
			RecurrenceSummary: FormatRecurrenceSummary(item.Recurrence),
			NextDate:          nextDate,
			OverdueCount:      overdueCount,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Item.IsActive != out[j].Item.IsActive {
			return out[i].Item.IsActive
		}
		return out[i].Item.CreatedAt.After(out[j].Item.CreatedAt)
	})
	return out, nil
}

func (s *Service) ListHistory(ctx context.Context, userID, tagID string, limit, offset int) (HistoryPage, error) {
	if tagID != "" {
		if _, err := uuid.Parse(tagID); err != nil {
			return HistoryPage{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "tagId 无效")
		}
	}
	if limit <= 0 {
		limit = defaultHistLimit
	}
	if limit > maxHistLimit {
		limit = maxHistLimit
	}
	if offset < 0 {
		offset = 0
	}

	items, err := s.repo.ListItems(ctx, userID)
	if err != nil {
		return HistoryPage{}, errs.Internal(fmt.Errorf("查询待办: %w", err))
	}
	occs, err := s.repo.ListOccurrencesForUser(ctx, userID)
	if err != nil {
		return HistoryPage{}, errs.Internal(fmt.Errorf("查询周期记录: %w", err))
	}

	itemByID := make(map[string]Item, len(items))
	all := make([]HistoryRecord, 0, 32)
	for _, item := range items {
		itemByID[item.ID] = item
		if item.Kind == KindOnce && item.Status == StatusCompleted && item.CompletedAt != nil {
			if tagID != "" && !hasTag(item.Tags, tagID) {
				continue
			}
			all = append(all, HistoryRecord{
				EntryKey:      "once:" + item.ID,
				ItemID:        item.ID,
				Kind:          KindOnce,
				Title:         item.Title,
				Note:          item.Note,
				ScheduledDate: item.DueDate,
				EffectiveDate: item.DueDate,
				Status:        StatusCompleted,
				CompletedAt:   *item.CompletedAt,
				Tags:          item.Tags,
			})
		}
	}
	for _, rec := range occs {
		if rec.Status != StatusCompleted && rec.Status != StatusSkipped {
			continue
		}
		item, ok := itemByID[rec.ItemID]
		if !ok {
			continue
		}
		if tagID != "" && !hasTag(item.Tags, tagID) {
			continue
		}
		title := rec.TitleSnapshot
		if title == "" {
			title = item.Title
		}
		note := rec.NoteSnapshot
		completedAt := item.UpdatedAt
		if rec.CompletedAt != nil {
			completedAt = *rec.CompletedAt
		}
		all = append(all, HistoryRecord{
			EntryKey:          fmt.Sprintf("recurring:%s:%s", item.ID, rec.ScheduledDate),
			ItemID:            item.ID,
			Kind:              KindRecurring,
			Title:             title,
			Note:              note,
			ScheduledDate:     rec.ScheduledDate,
			EffectiveDate:     rec.EffectiveDate,
			Status:            rec.Status,
			CompletedAt:       completedAt,
			RecurrenceSummary: FormatRecurrenceSummary(item.Recurrence),
			Tags:              item.Tags,
		})
	}

	sort.Slice(all, func(i, j int) bool {
		return all[i].CompletedAt.After(all[j].CompletedAt)
	})
	total := len(all)
	if offset >= total {
		return HistoryPage{Items: []HistoryRecord{}, Total: total}, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return HistoryPage{Items: all[offset:end], Total: total}, nil
}

// --- Helpers ---

func (s *Service) prepareOccurrenceTarget(ctx context.Context, userID, itemID, scheduledDate string) (Item, string, *OccurrenceRecord, error) {
	if _, err := uuid.Parse(itemID); err != nil {
		return Item{}, "", nil, errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
	}
	sched, err := validateDateStr(scheduledDate, "scheduledDate")
	if err != nil {
		return Item{}, "", nil, err
	}
	item, err := s.repo.GetItem(ctx, userID, itemID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Item{}, "", nil, errs.New(errs.CodeNotFound, http.StatusNotFound, "待办不存在")
		}
		return Item{}, "", nil, errs.Internal(fmt.Errorf("查询待办: %w", err))
	}
	if item.Kind != KindRecurring {
		return Item{}, "", nil, errs.New(errs.CodeConflict, http.StatusConflict, "单次待办不支持周期实例操作")
	}
	existing, err := s.repo.GetOccurrence(ctx, userID, itemID, sched)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Item{}, "", nil, errs.Internal(fmt.Errorf("查询周期实例: %w", err))
	}
	if err == nil {
		return item, sched, &existing, nil
	}
	// 无落库记录时，验证该 scheduledDate 确实属于该规则（避免写入无效期次）
	dates, err := ExpandOccurrences(scheduleSpecFromItem(item), sched, sched)
	if err != nil {
		return Item{}, "", nil, errs.Internal(fmt.Errorf("校验周期日期: %w", err))
	}
	if len(dates) == 0 {
		return Item{}, "", nil, errs.New(errs.CodeValidation, http.StatusBadRequest, "该日期不是此周期任务的触发日")
	}
	return item, sched, nil, nil
}

func projectRecurringEntries(item Item, bySched map[string]OccurrenceRecord, from, to string, includeClosed bool) ([]Entry, error) {
	summary := FormatRecurrenceSummary(item.Recurrence)
	seen := make(map[string]bool)
	entries := make([]Entry, 0)

	// 1. 若规则启用，展开区间 [from, to] 的虚拟期次
	if item.IsActive && from != "" && from <= to {
		dates, err := ExpandOccurrences(scheduleSpecFromItem(item), from, to)
		if err != nil {
			return nil, err
		}
		for _, sd := range dates {
			seen[sd] = true
			if rec, ok := bySched[sd]; ok {
				entries = append(entries, entryFromOccurrence(item, rec, summary))
			} else {
				entries = append(entries, Entry{
					EntryKey:          fmt.Sprintf("recurring:%s:%s", item.ID, sd),
					ItemID:            item.ID,
					Kind:              KindRecurring,
					Title:             item.Title,
					Note:              item.Note,
					ScheduledDate:     sd,
					EffectiveDate:     sd,
					IsRescheduled:     false,
					Status:            StatusPending,
					RecurrenceSummary: summary,
					Tags:              item.Tags,
				})
			}
		}
	}

	// 2. 合并不在本次虚拟展开中但已落库的记录（例如单期改期跨区间、或已暂停规则的历史已完成记录）
	for sd, rec := range bySched {
		if seen[sd] {
			continue
		}
		if !includeClosed && rec.Status != StatusPending {
			continue
		}
		if rec.EffectiveDate <= to {
			entries = append(entries, entryFromOccurrence(item, rec, summary))
		}
	}
	return entries, nil
}

func entryFromOnce(item Item) Entry {
	return Entry{
		EntryKey:      "once:" + item.ID,
		ItemID:        item.ID,
		Kind:          KindOnce,
		Title:         item.Title,
		Note:          item.Note,
		ScheduledDate: item.DueDate,
		EffectiveDate: item.DueDate,
		Status:        item.Status,
		CompletedAt:   item.CompletedAt,
		Tags:          item.Tags,
	}
}

func entryFromOccurrence(item Item, rec OccurrenceRecord, summary string) Entry {
	title := item.Title
	note := item.Note
	if rec.Status != StatusPending && rec.TitleSnapshot != "" {
		title = rec.TitleSnapshot
		note = rec.NoteSnapshot
	}
	return Entry{
		EntryKey:          fmt.Sprintf("recurring:%s:%s", item.ID, rec.ScheduledDate),
		ItemID:            item.ID,
		Kind:              KindRecurring,
		Title:             title,
		Note:              note,
		ScheduledDate:     rec.ScheduledDate,
		EffectiveDate:     rec.EffectiveDate,
		IsRescheduled:     rec.EffectiveDate != rec.ScheduledDate,
		Status:            rec.Status,
		CompletedAt:       rec.CompletedAt,
		RecurrenceSummary: summary,
		Tags:              item.Tags,
	}
}

func scheduleSpecFromItem(item Item) ScheduleSpec {
	return ScheduleSpec{
		Rule:       item.Recurrence,
		StartDate:  item.StartDate,
		ActiveFrom: item.ActiveFrom,
		EndDate:    item.EndDate,
	}
}

func indexOccurrences(occs []OccurrenceRecord) map[string]map[string]OccurrenceRecord {
	res := make(map[string]map[string]OccurrenceRecord)
	for _, rec := range occs {
		if res[rec.ItemID] == nil {
			res[rec.ItemID] = make(map[string]OccurrenceRecord)
		}
		res[rec.ItemID][rec.ScheduledDate] = rec
	}
	return res
}

func matchesFilters(item Item, tagID, keyword string) bool {
	if tagID != "" && !hasTag(item.Tags, tagID) {
		return false
	}
	if keyword != "" {
		if !strings.Contains(strings.ToLower(item.Title), keyword) &&
			!strings.Contains(strings.ToLower(item.Note), keyword) {
			return false
		}
	}
	return true
}

func hasTag(tags []Tag, tagID string) bool {
	for _, t := range tags {
		if t.ID == tagID {
			return true
		}
	}
	return false
}

func sortEntries(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].EffectiveDate != entries[j].EffectiveDate {
			return entries[i].EffectiveDate < entries[j].EffectiveDate
		}
		if entries[i].Status != entries[j].Status {
			return entries[i].Status == StatusPending
		}
		if entries[i].Title != entries[j].Title {
			return entries[i].Title < entries[j].Title
		}
		return entries[i].EntryKey < entries[j].EntryKey
	})
}

func (s *Service) resolveTagIDs(ctx context.Context, userID string, raw []string) ([]string, []Tag, error) {
	if len(raw) == 0 {
		return nil, []Tag{}, nil
	}
	seen := make(map[string]bool, len(raw))
	ids := make([]string, 0, len(raw))
	for _, id := range raw {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, err := uuid.Parse(id); err != nil {
			return nil, nil, errs.New(errs.CodeValidation, http.StatusBadRequest, "包含无效的标签 ID")
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) > maxTagsPerItem {
		return nil, nil, errs.New(errs.CodeValidation, http.StatusBadRequest, fmt.Sprintf("单条待办最多选择 %d 个标签", maxTagsPerItem))
	}
	tags, err := s.repo.VerifyTagIDs(ctx, userID, ids)
	if err != nil {
		return nil, nil, errs.Internal(fmt.Errorf("校验标签: %w", err))
	}
	if len(tags) != len(ids) {
		return nil, nil, errs.New(errs.CodeValidation, http.StatusBadRequest, "所选标签不存在或无权限")
	}
	return ids, tags, nil
}

func validateTitleNote(rawTitle, rawNote string) (string, string, error) {
	title := strings.TrimSpace(rawTitle)
	if n := utf8.RuneCountInString(title); n < 1 || n > maxTitleRune {
		return "", "", errs.New(errs.CodeValidation, http.StatusBadRequest, "标题长度必须在 1–100 个字符之间")
	}
	note := strings.TrimSpace(rawNote)
	if strings.ContainsRune(title, '\x00') || strings.ContainsRune(note, '\x00') {
		return "", "", errs.New(errs.CodeValidation, http.StatusBadRequest, "标题或备注含无效字符")
	}
	if utf8.RuneCountInString(note) > maxNoteRune {
		return "", "", errs.New(errs.CodeValidation, http.StatusBadRequest, "备注不能超过 500 个字符")
	}
	return title, note, nil
}

func validateTagInput(in TagInput) (string, string, error) {
	name := strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxTagNameRune {
		return "", "", errs.New(errs.CodeValidation, http.StatusBadRequest, "标签名称长度必须在 1–24 个字符之间")
	}
	if strings.ContainsRune(name, '\x00') {
		return "", "", errs.New(errs.CodeValidation, http.StatusBadRequest, "标签名称含无效字符")
	}
	color := strings.TrimSpace(in.Color)
	if color != "" && !isHexColor(color) {
		return "", "", errs.New(errs.CodeValidation, http.StatusBadRequest, "标签颜色必须是 #RRGGBB 格式")
	}
	return name, color, nil
}

func isHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func validateDateStr(raw, field string) (string, error) {
	t, err := parseDateUTC(strings.TrimSpace(raw))
	if err != nil {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, field+" 必须是 2000-01-01 至 2100-12-31 之间的 YYYY-MM-DD")
	}
	return t.Format(dateLayout), nil
}

func parseRecurrenceInput(in RecurrenceInput) (RecurrenceRule, error) {
	t := RecurrenceType(strings.TrimSpace(in.Type))
	rule := RecurrenceRule{
		Type:     t,
		Interval: in.Interval,
		Weekdays: in.Weekdays,
	}
	switch t {
	case RecurrenceMonthlyDay, RecurrenceYearly:
		rule.Month = in.Month
		rule.Day = in.DayOfMonth
	case RecurrenceLunarMonthlyDay, RecurrenceLunarYearly:
		rule.Month = in.LunarMonth
		rule.Day = in.LunarDay
	}
	valid, err := ValidateRecurrence(rule)
	if err != nil {
		return RecurrenceRule{}, errs.New(errs.CodeValidation, http.StatusBadRequest, err.Error())
	}
	return valid, nil
}

func mustAddDays(iso string, days int) string {
	t, err := parseDateUTC(iso)
	if err != nil {
		return iso
	}
	return t.AddDate(0, 0, days).Format(dateLayout)
}
