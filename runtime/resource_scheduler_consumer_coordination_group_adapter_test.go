package runtime

import (
	"context"
	"testing"
	"time"
)

func TestCoordinationGroupStateAdapterUsesGlobalSnapshotCAS(t *testing.T) {
	ctx := context.Background()
	aggregate := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationGroupStateStore(aggregate)
	if err != nil {
		t.Fatal(err)
	}

	first := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "group-a", Revision: 1, Epoch: 1, UpdatedAt: time.Now(),
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{},
		Assignment: ResourceRecoveryTaskConsumerAssignment{GroupID: "group-a", Epoch: 1},
	}
	if err := adapter.CompareAndSwap(ctx, 0, first); err != nil {
		t.Fatal(err)
	}

	loaded, ok, err := adapter.Load(ctx, "group-a")
	if err != nil || !ok {
		t.Fatalf("Load() = (%v, %v), want existing group", loaded, err)
	}
	if loaded.Revision != 1 || loaded.GroupID != "group-a" {
		t.Fatalf("unexpected group state: %+v", loaded)
	}

	// A group-state update advances both the group revision and global revision.
	next := cloneResourceRecoveryTaskConsumerGroupState(loaded)
	next.Revision = 2
	next.UpdatedAt = time.Now()
	if err := adapter.CompareAndSwap(ctx, 1, next); err != nil {
		t.Fatal(err)
	}
	snapshot, err := aggregate.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != 2 || snapshot.Groups["group-a"].Revision != 2 {
		t.Fatalf("global/group revisions diverged: global=%d group=%d", snapshot.Revision, snapshot.Groups["group-a"].Revision)
	}

	// A stale per-group revision must not publish a new aggregate snapshot.
	stale := cloneResourceRecoveryTaskConsumerGroupState(next)
	stale.Revision = 2
	if err := adapter.CompareAndSwap(ctx, 1, stale); err == nil {
		t.Fatal("stale group revision unexpectedly committed")
	}
	after, err := aggregate.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != 2 {
		t.Fatalf("stale write changed global revision: %d", after.Revision)
	}

	// Returned state must be detached from the aggregate snapshot.
	loaded.Members["mutated"] = ResourceRecoveryTaskConsumerGroupMember{ConsumerID: "mutated", Generation: 1}
	again, ok, err := adapter.Load(ctx, "group-a")
	if err != nil || !ok {
		t.Fatalf("reload failed: ok=%v err=%v", ok, err)
	}
	if _, exists := again.Members["mutated"]; exists {
		t.Fatal("adapter leaked mutable group state")
	}
}
