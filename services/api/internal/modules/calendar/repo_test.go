package calendar

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestCalendarRepoFiltersAndDeletesByOwner(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	owner, other := uuid.NewString(), uuid.NewString()
	users := auth.NewRepo(pool)
	for _, id := range []string{owner, other} {
		if err := users.CreateUser(ctx, id, id+"@example.test", "test-hash", "", "editor"); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepo(pool)
	event := Event{ID: uuid.NewString(), Date: "2026-12-12", Title: "测试事件", Note: "备注"}
	for _, item := range []struct {
		e     Event
		owner string
	}{
		{event, owner},
		{Event{ID: uuid.NewString(), Date: "2026-12-01", Title: "范围之外"}, owner},
		{Event{ID: uuid.NewString(), Date: event.Date, Title: "另一用户"}, other},
	} {
		if err := repo.CreateEvent(ctx, item.e, item.owner); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.DeleteEvent(ctx, other, event.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("其他用户无权删除事件: %v", err)
	}
	events, err := repo.EventsBetween(ctx, owner, event.Date, event.Date)
	if err != nil || len(events) != 1 || events[0] != event {
		t.Fatalf("列表须按所有者和日期筛选: %+v, %v", events, err)
	}
	if err := repo.DeleteEvent(ctx, owner, event.ID); err != nil {
		t.Fatal(err)
	}
	events, err = repo.EventsBetween(ctx, owner, event.Date, event.Date)
	if err != nil || len(events) != 0 {
		t.Fatalf("事件应已删除: %+v, %v", events, err)
	}
}
