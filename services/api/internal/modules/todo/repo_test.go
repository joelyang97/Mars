package todo

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func newFixedService(repo *Repo, today string) *Service {
	t, _ := time.ParseInLocation(dateLayout, today, siteLocation)
	t = t.Add(10 * time.Hour)
	svc := NewService(repo)
	svc.now = func() time.Time { return t }
	return svc
}

func seedUser(t *testing.T, ctx context.Context, repo *auth.Repo, email string) string {
	t.Helper()
	uid := uuid.NewString()
	if err := repo.CreateUser(ctx, uid, email, "test-hash", "", "owner"); err != nil {
		t.Fatal(err)
	}
	return uid
}

func TestTodo_TagsUniquenessAndUserIsolation(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	authRepo := auth.NewRepo(pool)
	userA := seedUser(t, ctx, authRepo, "todo-a@example.com")
	userB := seedUser(t, ctx, authRepo, "todo-b@example.com")

	svc := newFixedService(NewRepo(pool), "2026-12-31")

	tag, err := svc.CreateTag(ctx, userA, TagInput{Name: "Finance", Color: "#2f7f96"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	// Case-insensitive duplicate for same user must return 409
	_, err = svc.CreateTag(ctx, userA, TagInput{Name: "finance", Color: "#111111"})
	if e, ok := err.(*errs.Error); !ok || e.Status != http.StatusConflict {
		t.Fatalf("expected 409 duplicate tag, got %v", err)
	}
	// Different user can use same tag name
	if _, err := svc.CreateTag(ctx, userB, TagInput{Name: "Finance", Color: "#2f7f96"}); err != nil {
		t.Fatalf("userB CreateTag should succeed, got %v", err)
	}
	// User B cannot delete User A's tag
	if err := svc.DeleteTag(ctx, userB, tag.ID); err == nil {
		t.Fatalf("expected 404 deleting other user's tag")
	}
}

func TestTodo_RecurringLifecycleSnapshotsAndSkipOverdue(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := seedUser(t, ctx, auth.NewRepo(pool), "todo-rec@example.com")
	svc := newFixedService(NewRepo(pool), "2026-12-31")

	tagFin, err := svc.CreateTag(ctx, userID, TagInput{Name: "财务", Color: "#2f7f96"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Create monthly_last_day recurring item starting 2026-10-01
	// Expected scheduled dates up to 2027-01-31: 2026-10-31, 2026-11-30, 2026-12-31, 2027-01-31
	start := "2026-10-01"
	recItem, err := svc.CreateItem(ctx, userID, CreateItemInput{
		Kind:      "recurring",
		Title:     "月底对账与预算",
		Note:      "原始备注",
		TagIDs:    []string{tagFin.ID},
		StartDate: &start,
		Recurrence: &RecurrenceInput{
			Type: "monthly_last_day",
		},
	})
	if err != nil {
		t.Fatalf("CreateItem recurring failed: %v", err)
	}

	// 2. Complete 2026-10-31 occurrence -> snapshot should lock title "月底对账与预算"
	if err := svc.CompleteOccurrence(ctx, userID, recItem.ID, "2026-10-31"); err != nil {
		t.Fatalf("CompleteOccurrence failed: %v", err)
	}

	// 3. Reschedule 2026-12-31 to 2026-12-29
	if err := svc.RescheduleOccurrence(ctx, userID, recItem.ID, "2026-12-31", RescheduleInput{EffectiveDate: "2026-12-29"}); err != nil {
		t.Fatalf("RescheduleOccurrence failed: %v", err)
	}

	// 4. Edit title only -> must preserve completed snapshot AND keep pending reschedule!
	newTitle := "月底全渠道对账与预算"
	if _, err := svc.UpdateItem(ctx, userID, recItem.ID, UpdateItemInput{Title: &newTitle}); err != nil {
		t.Fatalf("UpdateItem title failed: %v", err)
	}

	// Check calendar occurrences in Dec 2026: 2026-12-31 moved to 2026-12-29 with new title
	decOccs, err := svc.OccurrencesBetween(ctx, userID, "2026-12-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(decOccs) != 1 || decOccs[0].EffectiveDate != "2026-12-29" || !decOccs[0].IsRescheduled || decOccs[0].Title != newTitle {
		t.Fatalf("unexpected Dec occurrences: %+v", decOccs)
	}

	// Check history: 2026-10-31 kept old title snapshot
	hist, err := svc.ListHistory(ctx, userID, "", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if hist.Total != 1 || hist.Items[0].Title != "月底对账与预算" {
		t.Fatalf("expected snapshot title '月底对账与预算', got %+v", hist.Items)
	}

	// Check board on 2026-12-31: 2026-11-30 and rescheduled 2026-12-29 are both overdue!
	board, err := svc.Board(ctx, userID, BoardQuery{UpcomingDays: 35, TagID: tagFin.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Overdue) != 2 {
		t.Fatalf("expected 2 overdue entries (11-30 and rescheduled 12-29), got %d: %+v", len(board.Overdue), board.Overdue)
	}
	if len(board.Upcoming) != 1 || board.Upcoming[0].EffectiveDate != "2027-01-31" {
		t.Fatalf("expected 1 upcoming entry on 2027-01-31, got %+v", board.Upcoming)
	}

	// 5. SkipAllOverdue -> clears both overdue occurrences
	skipped, err := svc.SkipAllOverdue(ctx, userID, recItem.ID)
	if err != nil {
		t.Fatalf("SkipAllOverdue failed: %v", err)
	}
	if skipped != 2 {
		t.Fatalf("expected skipped=2, got %d", skipped)
	}
	boardAfter, err := svc.Board(ctx, userID, BoardQuery{UpcomingDays: 35})
	if err != nil {
		t.Fatal(err)
	}
	if len(boardAfter.Overdue) != 0 {
		t.Fatalf("expected 0 overdue after skip-all, got %+v", boardAfter.Overdue)
	}

	// 6. Pause and resume on a later date -> activeFrom advances to today
	inactive := false
	if _, err := svc.UpdateItem(ctx, userID, recItem.ID, UpdateItemInput{IsActive: &inactive}); err != nil {
		t.Fatal(err)
	}
	svcLater := newFixedService(NewRepo(pool), "2027-04-15")
	active := true
	resumed, err := svcLater.UpdateItem(ctx, userID, recItem.ID, UpdateItemInput{IsActive: &active})
	if err != nil {
		t.Fatal(err)
	}
	if resumed.ActiveFrom != "2027-04-15" {
		t.Fatalf("expected activeFrom=2027-04-15 on resume, got %q", resumed.ActiveFrom)
	}
}
