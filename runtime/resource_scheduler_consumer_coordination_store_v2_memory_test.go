package runtime

import (
	"context"
	"sync"
	"strings"
	"testing"
)

func TestMemoryCoordinationStoreV2CASAndDetachedLoad(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	first, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	first.Revision = 1
	if err := store.CompareAndSwap(context.Background(), 0, first); err != nil { t.Fatal(err) }
	stale := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(first)
	stale.Revision = 2
	if err := store.CompareAndSwap(context.Background(), 0, stale); err == nil {
		t.Fatal("stale CAS unexpectedly succeeded")
	}
	loaded, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	if loaded.Revision != 1 { t.Fatalf("revision = %d, want 1", loaded.Revision) }
}

func TestMemoryCoordinationStoreV2ConcurrentCASHasSingleWinner(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	const contenders = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			snapshot, err := store.Load(context.Background())
			if err != nil { t.Error(err); return }
			snapshot.Revision++
			err = store.CompareAndSwap(context.Background(), 0, snapshot)
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 { t.Fatalf("successful CAS count = %d, want 1", successes) }
}


func TestMemoryCoordinationStoreV2RejectsRevisionOverflow(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	maxRevision := ^uint64(0)
	store.snapshot.Revision = maxRevision

	next := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 0,
		Groups:   map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases:   map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners:   []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects:  []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	err := store.CompareAndSwap(context.Background(), maxRevision, next)
	if err == nil || !strings.Contains(err.Error(), "revision overflow") {
		t.Fatalf("CompareAndSwap error = %v, want revision overflow", err)
	}
	loaded, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Revision != maxRevision {
		t.Fatalf("revision = %d, want %d", loaded.Revision, maxRevision)
	}
}
