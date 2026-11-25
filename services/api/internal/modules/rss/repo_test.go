package rss

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestConcurrentFeedCreationHonorsLimit(t *testing.T) {
	pool := testdb.Open(t)
	repo := NewRepo(pool)
	const limit = 3
	var workers sync.WaitGroup
	failures := make(chan error, 12)
	for index := 0; index < cap(failures); index++ {
		workers.Go(func() {
			err := repo.CreateFeed(t.Context(), Feed{ID: uuid.NewString(), URL: "https://example.com/" + uuid.NewString()}, limit)
			if err != nil && !errors.Is(err, ErrLimit) {
				failures <- err
			}
		})
	}
	workers.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	feeds, err := repo.Feeds(t.Context())
	if err != nil || len(feeds) != limit {
		t.Fatalf("订阅源必须恰好封顶 %d，实际 %d，错误 %v", limit, len(feeds), err)
	}
}

func TestSaveFetchIsIdempotentAfterRetention(t *testing.T) {
	pool := testdb.Open(t)
	repo := NewRepo(pool)
	feed := Feed{ID: uuid.NewString(), URL: "https://example.com/feed"}
	if err := repo.CreateFeed(t.Context(), feed, maxFeeds); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	items := make([]Item, 60)
	for index := range items {
		items[index] = Item{ID: uuid.NewString(), GUID: fmt.Sprint(index), PublishedAt: now.Add(-time.Duration(index) * time.Hour)}
	}
	for attempt := 0; attempt < 2; attempt++ {
		added, total, err := repo.SaveFetch(t.Context(), feed, items, now, itemKeepLimit)
		wantAdded := 50
		if attempt > 0 {
			wantAdded = 0
		}
		if err != nil || added != wantAdded || total != 50 {
			t.Fatalf("刷新 %d: added/total=%d/%d，错误 %v", attempt, added, total, err)
		}
	}
}
