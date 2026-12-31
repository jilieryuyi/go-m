package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestFileFencedStateStorePersistsAtomicLeaseAndCheckpoint(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "consumer-state.json")
	store, err := NewFileResourceRecoveryTaskEventConsumerStateStore(path)
	if err != nil { t.Fatal(err) }
	oldLease, err := store.Acquire(ctx, "file-group", "worker-a", time.Second)
	if err != nil { t.Fatal(err) }
	if err := store.SaveFenced(ctx, oldLease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:4}); err != nil { t.Fatal(err) }

	reopened, err := NewFileResourceRecoveryTaskEventConsumerStateStore(path)
	if err != nil { t.Fatal(err) }
	if err := reopened.Release(ctx, oldLease); err != nil { t.Fatal(err) }
	newLease, err := reopened.Acquire(ctx, "file-group", "worker-b", time.Second)
	if err != nil { t.Fatal(err) }
	if newLease.Generation != oldLease.Generation+1 { t.Fatalf("generation = %d, want %d", newLease.Generation, oldLease.Generation+1) }
	if err := reopened.SaveFenced(ctx, oldLease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:100}); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) {
		t.Fatalf("stale fenced save error = %v", err)
	}
	checkpoint, ok, err := reopened.Get(ctx, "worker-a")
	if err != nil || !ok || checkpoint.Sequence != 4 { t.Fatalf("checkpoint=%+v ok=%v err=%v", checkpoint, ok, err) }
	if err := reopened.SaveFenced(ctx, newLease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-b", Sequence:7}); err != nil { t.Fatal(err) }
}

func TestFencedStateStoreInterfaces(t *testing.T) {
	var _ ResourceRecoveryTaskEventConsumerLeaseStore = (*MemoryResourceRecoveryTaskEventConsumerStateStore)(nil)
	var _ ResourceRecoveryTaskEventCheckpointStore = (*MemoryResourceRecoveryTaskEventConsumerStateStore)(nil)
	var _ ResourceRecoveryTaskEventFencedCheckpointStore = (*MemoryResourceRecoveryTaskEventConsumerStateStore)(nil)
	var _ ResourceRecoveryTaskEventConsumerLeaseStore = (*FileResourceRecoveryTaskEventConsumerStateStore)(nil)
	var _ ResourceRecoveryTaskEventCheckpointStore = (*FileResourceRecoveryTaskEventConsumerStateStore)(nil)
	var _ ResourceRecoveryTaskEventFencedCheckpointStore = (*FileResourceRecoveryTaskEventConsumerStateStore)(nil)
}
