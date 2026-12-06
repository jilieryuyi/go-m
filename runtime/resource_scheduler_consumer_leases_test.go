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
