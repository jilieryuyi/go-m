package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMemoryConsumerLeaseOwnershipRenewalAndFencing(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	first, err := store.Acquire(ctx, "group-a", "worker-a", time.Minute)
	if err != nil { t.Fatal(err) }
	if _, err := store.Acquire(ctx, "group-a", "worker-b", time.Minute); !errors.Is(err, ErrResourceRecoveryConsumerLeaseHeld) { t.Fatalf("second owner error = %v", err) }
	renewed, err := store.Renew(ctx, first, time.Minute)
	if err != nil { t.Fatal(err) }
	if renewed.Generation != first.Generation { t.Fatalf("renew changed generation: %d -> %d", first.Generation, renewed.Generation) }
	if err := store.Release(ctx, renewed); err != nil { t.Fatal(err) }
	second, err := store.Acquire(ctx, "group-a", "worker-b", time.Minute)
	if err != nil { t.Fatal(err) }
	if second.Generation != first.Generation+1 { t.Fatalf("generation = %d, want %d", second.Generation, first.Generation+1) }
	if _, err := store.Renew(ctx, first, time.Minute); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("stale renewal error = %v", err) }
	if err := store.Release(ctx, first); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("stale release error = %v", err) }
}

func TestMemoryConsumerLeaseExpiredOwnerIsFenced(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	first, err := store.Acquire(ctx, "group-expire", "worker-old", time.Millisecond)
	if err != nil { t.Fatal(err) }
	time.Sleep(5 * time.Millisecond)
	second, err := store.Acquire(ctx, "group-expire", "worker-new", time.Minute)
	if err != nil { t.Fatal(err) }
	if second.Generation != first.Generation+1 { t.Fatalf("generation = %d, want %d", second.Generation, first.Generation+1) }
	if _, err := store.Renew(ctx, first, time.Minute); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("expired owner renewal error = %v", err) }
}

func TestMemoryConsumerLeaseConcurrentAcquireHasSingleOwner(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	ctx := context.Background()
	const workers = 24
	var wg sync.WaitGroup
	var mu sync.Mutex
	granted := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := store.Acquire(ctx, "group-race", fmt.Sprintf("worker-%d", i), time.Minute); err == nil {
				mu.Lock()
				granted++
				mu.Unlock()
			} else if !errors.Is(err, ErrResourceRecoveryConsumerLeaseHeld) {
				t.Errorf("Acquire: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if granted != 1 { t.Fatalf("granted leases = %d, want exactly 1", granted) }
}

func TestFileConsumerLeasePersistsFencingGeneration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "leases.json")
	ctx := context.Background()
	store, err := NewFileResourceRecoveryTaskEventConsumerLeaseStore(path)
	if err != nil { t.Fatal(err) }
	first, err := store.Acquire(ctx, "group-file", "worker-a", time.Minute)
	if err != nil { t.Fatal(err) }
	if err := store.Release(ctx, first); err != nil { t.Fatal(err) }
	reopened, err := NewFileResourceRecoveryTaskEventConsumerLeaseStore(path)
	if err != nil { t.Fatal(err) }
	second, err := reopened.Acquire(ctx, "group-file", "worker-b", time.Minute)
	if err != nil { t.Fatal(err) }
	if second.Generation != first.Generation+1 { t.Fatalf("reopened generation = %d, want %d", second.Generation, first.Generation+1) }
	if _, err := reopened.Renew(ctx, first, time.Minute); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("stale lease renewal error = %v", err) }
}

func TestConsumerLeaseRejectsInvalidRequestsAndCanceledContext(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	if _, err := store.Acquire(context.Background(), "", "worker", time.Second); err == nil { t.Fatal("expected empty group ID to fail") }
	if _, err := store.Acquire(context.Background(), "group", "worker", 0); err == nil { t.Fatal("expected non-positive TTL to fail") }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Acquire(ctx, "group", "worker", time.Second); !errors.Is(err, context.Canceled) { t.Fatalf("Acquire error = %v, want context.Canceled", err) }
}


func TestFileConsumerLeaseInstancesSerializeConcurrentAcquire(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "shared", "leases.json")
	first, err := NewFileResourceRecoveryTaskEventConsumerLeaseStore(path)
	if err != nil { t.Fatal(err) }
	second, err := NewFileResourceRecoveryTaskEventConsumerLeaseStore(path)
	if err != nil { t.Fatal(err) }

	type result struct {
		lease ResourceRecoveryTaskEventConsumerLease
		err error
		store *FileResourceRecoveryTaskEventConsumerLeaseStore
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, item := range []struct {
		store *FileResourceRecoveryTaskEventConsumerLeaseStore
		consumer string
	}{{first, "worker-a"}, {second, "worker-b"}} {
		wg.Add(1)
		go func(store *FileResourceRecoveryTaskEventConsumerLeaseStore, consumer string) {
			defer wg.Done()
			<-start
			lease, err := store.Acquire(ctx, "shared-group", consumer, time.Minute)
			results <- result{lease: lease, err: err, store: store}
		}(item.store, item.consumer)
	}
	close(start)
	wg.Wait()
	close(results)

	granted := 0
	var winner result
	for got := range results {
		if got.err == nil {
			granted++
			winner = got
			continue
		}
		if !errors.Is(got.err, ErrResourceRecoveryConsumerLeaseHeld) {
			t.Fatalf("unexpected acquire error: %v", got.err)
		}
	}
	if granted != 1 { t.Fatalf("granted leases = %d, want exactly one", granted) }

	// Both instances must observe the committed owner after refreshing under the shared lock.
	if err := first.Validate(ctx, winner.lease); err != nil { t.Fatalf("first instance cannot validate winner: %v", err) }
	if err := second.Validate(ctx, winner.lease); err != nil { t.Fatalf("second instance cannot validate winner: %v", err) }
	loser := first
	if winner.store == first { loser = second }
	stale := winner.lease
	stale.ConsumerID = "not-the-owner"
	if err := loser.Validate(ctx, stale); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) {
		t.Fatalf("stale owner validation error = %v, want lease lost", err)
	}
}


func TestConsumerLeaseStoresRejectGenerationOverflow(t *testing.T) {
	maxGeneration := ^uint64(0)
	expired := ResourceRecoveryTaskEventConsumerLease{
		GroupID: "overflow-group", ConsumerID: "old-worker", Generation: maxGeneration,
		ExpiresAt: time.Now().Add(-time.Minute), UpdatedAt: time.Now().Add(-time.Hour),
	}

	t.Run("memory", func(t *testing.T) {
		store := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
		store.leases = map[string]ResourceRecoveryTaskEventConsumerLease{"overflow-group": expired}
		if _, err := store.Acquire(context.Background(), "overflow-group", "new-worker", time.Minute); err == nil || !strings.Contains(err.Error(), "generation overflow") {
			t.Fatalf("Acquire error = %v, want generation overflow", err)
		}
		got := store.leases["overflow-group"]
		if got.Generation != maxGeneration || got.ConsumerID != "old-worker" {
			t.Fatalf("overflow changed lease: %+v", got)
		}
	})

	t.Run("file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "leases.json")
		data, err := json.Marshal(resourceRecoveryConsumerLeaseSnapshot{Version: 1, Leases: map[string]ResourceRecoveryTaskEventConsumerLease{"overflow-group": expired}})
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
		store, err := NewFileResourceRecoveryTaskEventConsumerLeaseStore(path)
		if err != nil { t.Fatal(err) }
		if _, err := store.Acquire(context.Background(), "overflow-group", "new-worker", time.Minute); err == nil || !strings.Contains(err.Error(), "generation overflow") {
			t.Fatalf("Acquire error = %v, want generation overflow", err)
		}
		reopened, err := NewFileResourceRecoveryTaskEventConsumerLeaseStore(path)
		if err != nil { t.Fatal(err) }
		got := reopened.leases["overflow-group"]
		if got.Generation != maxGeneration || got.ConsumerID != "old-worker" {
			t.Fatalf("persisted lease changed after overflow: %+v", got)
		}
	})
}

func TestConsumerLeaseDirectorySyncReportsOpenFailure(t *testing.T) {
	err := syncResourceRecoveryConsumerLeaseDirectory(filepath.Join(t.TempDir(), "missing"))
	if err == nil || !strings.Contains(err.Error(), "open consumer lease directory") {
		t.Fatalf("directory sync error = %v, want explicit open failure", err)
	}
}
