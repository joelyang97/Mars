package worldclock

import (
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestConcurrentZoneCreationHonorsPerUserLimit(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	err := auth.NewRepo(pool).CreateUser(ctx, userID, "clock@example.com", "test-hash", "", "owner")
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(pool)
	var workers sync.WaitGroup
	failures := make(chan error, 20)
	for index := 0; index < cap(failures); index++ {
		workers.Go(func() {
			err := repo.CreateZone(ctx, Zone{ID: uuid.NewString(), Timezone: uuid.NewString()}, userID, maxZones)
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
	zones, err := repo.Zones(ctx, userID)
	if err != nil || len(zones) != maxZones {
		t.Fatalf("时区必须恰好封顶 %d，实际 %d，错误 %v", maxZones, len(zones), err)
	}
}
