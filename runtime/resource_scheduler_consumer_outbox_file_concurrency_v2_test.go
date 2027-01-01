package runtime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestOutboxClaimsAreExclusiveAcrossIndependentFileStoreInstances(t *testing.T) {
	ctx := context.Background()
	memoryStore, _, token := newOutboxFixture(t)
	initial, err := memoryStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial.Revision = 1

	path := filepath.Join(t.TempDir(), "coordination.json")
	seedStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seedStore.CompareAndSwap(ctx, 0, initial); err != nil {
		t.Fatalf("seed file coordination store: %v", err)
	}
	seedAdapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(seedStore)
	if err != nil {
		t.Fatal(err)
	}

	const total = 48
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("file-outbox-%03d", i)
		if err := seedAdapter.CommitFencedOutbox(ctx, token, "file-effect-"+id, id, []byte(id)); err != nil {
			t.Fatalf("commit %s: %v", id, err)
		}
	}

	const workers = 6
	adapters := make([]*ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2, workers)
	for i := range adapters {
		store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
		if err != nil {
			t.Fatalf("open independent file store %d: %v", i, err)
		}
		adapters[i], err = NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
		if err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	claimedIDs := make(map[string]string, total)
	var group sync.WaitGroup
	errs := make(chan error, total*workers)
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func(worker int) {
			defer group.Done()
			workerID := fmt.Sprintf("file-worker-%02d", worker)
			for round := 0; round < total; round++ {
				records, err := adapters[worker].ClaimOutboxBatch(ctx, workerID, time.Minute, 4)
				if err != nil {
					errs <- fmt.Errorf("%s claim: %w", workerID, err)
					return
				}
				if len(records) == 0 {
					return
				}
				mu.Lock()
				for _, record := range records {
					if previous, exists := claimedIDs[record.ID]; exists {
						errs <- fmt.Errorf("record %s claimed by both %s and %s", record.ID, previous, workerID)
					} else {
						claimedIDs[record.ID] = workerID
					}
				}
				mu.Unlock()
			}
		}(worker)
	}
	group.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if len(claimedIDs) != total {
		t.Fatalf("distinct claimed records = %d, want %d", len(claimedIDs), total)
	}

	finalStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		t.Fatal(err)
	}
	finalSnapshot, err := finalStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	delivering := 0
	for _, record := range finalSnapshot.Outbox {
		if record.State == ResourceRecoveryTaskConsumerOutboxDelivering {
			delivering++
		}
	}
	if delivering != total {
		t.Fatalf("persisted delivering records = %d, want %d", delivering, total)
	}
}


func TestFenceFileLockWaitHonorsContextWithinProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coordination.json.lock")
	held := retainResourceRecoveryTaskConsumerFenceProcessLock(path)
	held.gate <- struct{}{}
	defer releaseResourceRecoveryTaskConsumerFenceProcessLock(path, held)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	_, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, path)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquire while local lock is held = %v, want context deadline exceeded", err)
	}

}
