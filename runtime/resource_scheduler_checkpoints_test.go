package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestMemoryResourceRecoveryTaskEventCheckpointMonotonic(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventCheckpointStore()
	ctx := context.Background()
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:12}); err != nil { t.Fatal(err) }
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:8}); err == nil { t.Fatal("expected backward checkpoint update to fail") }
	got, ok, err := store.Get(ctx, "worker-a")
	if err != nil || !ok || got.Sequence != 12 { t.Fatalf("Get = (%+v, %v, %v), want sequence 12", got, ok, err) }
}

func TestMemoryResourceRecoveryTaskEventCheckpointConcurrentAdvances(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventCheckpointStore()
	ctx := context.Background()
	const writers = 32
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 1; i <= writers; i++ {
		wg.Add(1)
		go func(sequence uint64) {
			defer wg.Done()
			errs <- store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"parallel", Sequence:sequence})
		}(uint64(i))
	}
	wg.Wait()
	close(errs)
	for range errs { /* lower concurrent advances may correctly lose the monotonic race */ }
	got, ok, err := store.Get(ctx, "parallel")
	if err != nil || !ok || got.Sequence != writers { t.Fatalf("final checkpoint = (%+v, %v, %v), want sequence %d", got, ok, err, writers) }
}

func TestFileResourceRecoveryTaskEventCheckpointPersistsAndRejectsRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "checkpoints.json")
	store, err := NewFileResourceRecoveryTaskEventCheckpointStore(path)
	if err != nil { t.Fatal(err) }
	ctx := context.Background()
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"consumer-1", Sequence:42}); err != nil { t.Fatal(err) }
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"consumer-1", Sequence:41}); err == nil { t.Fatal("expected rollback to fail") }
	reopened, err := NewFileResourceRecoveryTaskEventCheckpointStore(path)
	if err != nil { t.Fatal(err) }
	got, ok, err := reopened.Get(ctx, "consumer-1")
	if err != nil || !ok || got.Sequence != 42 { t.Fatalf("reopened Get = (%+v, %v, %v), want sequence 42", got, ok, err) }
}

func TestResourceRecoveryTaskEventCheckpointValidation(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventCheckpointStore()
	if err := store.Save(context.Background(), ResourceRecoveryTaskEventCheckpoint{}); err == nil { t.Fatal("expected empty consumer ID to fail") }
	if _, _, err := store.Get(context.Background(), ""); err == nil { t.Fatal("expected empty consumer ID lookup to fail") }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"c", Sequence:1}); !errors.Is(err, context.Canceled) { t.Fatalf("Save error = %v, want context.Canceled", err) }
}
