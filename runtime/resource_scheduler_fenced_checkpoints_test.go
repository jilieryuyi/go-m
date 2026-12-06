package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFencedCheckpointRejectsStaleGeneration(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerStateStore()
	oldLease, err := store.Acquire(ctx, "group-fenced", "worker-a", time.Second)
	if err != nil { t.Fatal(err) }
	if err := store.SaveFenced(ctx, oldLease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:10}); err != nil { t.Fatal(err) }
	if err := store.Release(ctx, oldLease); err != nil { t.Fatal(err) }
	newLease, err := store.Acquire(ctx, "group-fenced", "worker-b", time.Second)
	if err != nil { t.Fatal(err) }
	if newLease.Generation != oldLease.Generation+1 { t.Fatalf("generation = %d, want %d", newLease.Generation, oldLease.Generation+1) }
	err = store.SaveFenced(ctx, oldLease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:99})
	if !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("stale SaveFenced error = %v", err) }
	checkpoint, ok, err := store.Get(ctx, "worker-a")
	if err != nil || !ok { t.Fatalf("Get checkpoint: ok=%v err=%v", ok, err) }
	if checkpoint.Sequence != 10 { t.Fatalf("stale checkpoint advanced to %d", checkpoint.Sequence) }
}

func TestFencedCheckpointRejectsExpiredLease(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerStateStore()
	lease, err := store.Acquire(ctx, "group-expired", "worker-a", 15*time.Millisecond)
	if err != nil { t.Fatal(err) }
	time.Sleep(25 * time.Millisecond)
	err = store.SaveFenced(ctx, lease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:1})
	if !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("expired SaveFenced error = %v", err) }
}

func TestEventConsumerAcknowledgeFenced(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerStateStore()
	lease, err := store.Acquire(ctx, "group-ack", "consumer-a", time.Second)
	if err != nil { t.Fatal(err) }
	consumer := &ResourceRecoveryTaskEventConsumer{
		ConsumerID:"consumer-a", lastDelivered:8, acknowledged:3, checkpoints:store,
	}
	if err := consumer.AcknowledgeFenced(ctx, 8, lease); err != nil { t.Fatal(err) }
	checkpoint, ok, err := store.Get(ctx, "consumer-a")
	if err != nil || !ok || checkpoint.Sequence != 8 { t.Fatalf("checkpoint=%+v ok=%v err=%v", checkpoint, ok, err) }
	if err := store.Release(ctx, lease); err != nil { t.Fatal(err) }
	newLease, err := store.Acquire(ctx, "group-ack", "consumer-b", time.Second)
	if err != nil { t.Fatal(err) }
	consumer.lastDelivered = 12
	if err := consumer.AcknowledgeFenced(ctx, 12, lease); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) {
		t.Fatalf("stale consumer acknowledgement error = %v", err)
	}
	checkpoint, _, _ = store.Get(ctx, "consumer-a")
	if checkpoint.Sequence != 8 { t.Fatalf("stale acknowledgement advanced checkpoint to %d", checkpoint.Sequence) }
	if err := store.Release(ctx, newLease); err != nil { t.Fatal(err) }
}

func TestFencedCheckpointRejectsConsumerMismatchAndBackwardSequence(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskEventConsumerStateStore()
	lease, err := store.Acquire(ctx, "group-validation", "worker-a", time.Second)
	if err != nil { t.Fatal(err) }
	if err := store.SaveFenced(ctx, lease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"someone-else", Sequence:1}); err == nil {
		t.Fatal("expected consumer mismatch to fail")
	}
	if err := store.SaveFenced(ctx, lease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:5}); err != nil { t.Fatal(err) }
	if err := store.SaveFenced(ctx, lease, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:4}); err == nil {
		t.Fatal("expected backwards checkpoint to fail")
	}
}
