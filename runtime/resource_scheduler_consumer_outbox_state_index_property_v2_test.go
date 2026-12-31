package runtime

import (
	"context"
	"math/rand"
	"reflect"
	"testing"
	"time"
)

func TestOutboxStateIndexRandomTransitionsMatchCanonicalSnapshot(t *testing.T) {
	rng := rand.New(rand.NewSource(285))
	snapshot := newBenchmarkOutboxSnapshotV2(257)
	states := []ResourceRecoveryTaskConsumerOutboxState{
		ResourceRecoveryTaskConsumerOutboxPending,
		ResourceRecoveryTaskConsumerOutboxRetryable,
		ResourceRecoveryTaskConsumerOutboxDelivering,
		ResourceRecoveryTaskConsumerOutboxDelivered,
		ResourceRecoveryTaskConsumerOutboxDeadLetter,
	}
	for step := 0; step < 750; step++ {
		batchSize := 1 + rng.Intn(17)
		changes := make(map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1, batchSize)
		positions := make(map[string]int, batchSize)
		for len(changes) < batchSize {
			position := rng.Intn(len(snapshot.Outbox))
			record := &snapshot.Outbox[position]
			if _, exists := changes[record.ID]; exists {
				continue
			}
			next := states[rng.Intn(len(states))]
			changes[record.ID] = resourceRecoveryTaskConsumerOutboxStateChangeV1{
				From: record.State,
				To: next,
			}
			positions[record.ID] = position
		}
		for id, change := range changes {
			snapshot.Outbox[positions[id]].State = change.To
		}
		if err := applyResourceRecoveryTaskConsumerOutboxStateChangesV1(&snapshot, changes); err != nil {
			t.Fatalf("step %d: apply transitions: %v", step, err)
		}
		if err := validateResourceRecoveryTaskConsumerOutboxIndexV1(snapshot); err != nil {
			t.Fatalf("step %d: validate index: %v", step, err)
		}
		if step%25 == 0 {
			// Rebuilding from canonical records is the reference implementation.
			reference := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
			rebuildResourceRecoveryTaskConsumerOutboxIndexV1(&reference)
			if len(reference.OutboxIndex.ByState) != len(snapshot.OutboxIndex.ByState) {
				t.Fatalf("step %d: state bucket count differs", step)
			}
			for _, state := range states {
				got, want := snapshot.OutboxIndex.ByState[state], reference.OutboxIndex.ByState[state]
				if len(got) != len(want) {
					t.Fatalf("step %d state %q: got %d entries, want %d", step, state, len(got), len(want))
				}
				for i := range got {
					if got[i] != want[i] {
						t.Fatalf("step %d state %q entry %d: got %+v, want %+v", step, state, i, got[i], want[i])
					}
				}
			}
		}
	}
}

func TestOutboxStateIndexTransitionRejectsCorruptSourceWithoutIndexMutation(t *testing.T) {
	snapshot := newBenchmarkOutboxSnapshotV2(3)
	record := &snapshot.Outbox[1]
	from := record.State
	to := ResourceRecoveryTaskConsumerOutboxDelivered
	record.State = to
	// Corrupt the source bucket by removing the record before applying the
	// transition. The helper must validate all source entries before mutation.
	entries := snapshot.OutboxIndex.ByState[from]
	snapshot.OutboxIndex.ByState[from] = entries[:1]
	before := cloneResourceRecoveryTaskConsumerOutboxIndexV1(snapshot.OutboxIndex)
	err := applyResourceRecoveryTaskConsumerOutboxStateChangesV1(&snapshot, map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1{
		record.ID: {From: from, To: to},
	})
	if err == nil {
		t.Fatal("accepted a transition with a missing source-state entry")
	}
	if len(snapshot.OutboxIndex.ByState[from]) != len(before.ByState[from]) {
		t.Fatal("failed transition partially changed source bucket")
	}
	if len(snapshot.OutboxIndex.ByState[to]) != len(before.ByState[to]) {
		t.Fatal("failed transition partially changed target bucket")
	}
}

func TestOutboxExpiredLeaseFencesPreviousWorkerAck(t *testing.T) {
	ctx := context.Background()
	_, adapter, token := newOutboxFixture(t)
	if err := adapter.CommitFencedOutbox(ctx, token, "fence-effect", "fence-record", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	first, err := adapter.ClaimOutboxBatch(ctx, "worker-old", 35*time.Millisecond, 1)
	if err != nil || len(first) != 1 {
		t.Fatalf("first claim = %d, %v", len(first), err)
	}
	time.Sleep(50 * time.Millisecond)
	second, err := adapter.ClaimOutboxBatch(ctx, "worker-new", time.Minute, 1)
	if err != nil || len(second) != 1 {
		t.Fatalf("reclaim = %d, %v", len(second), err)
	}
	if second[0].DeliveryGeneration <= first[0].DeliveryGeneration {
		t.Fatalf("generation did not advance: old=%d new=%d", first[0].DeliveryGeneration, second[0].DeliveryGeneration)
	}
	if err := adapter.AckOutboxBatch(ctx, "worker-old", map[string]uint64{
		"fence-record": first[0].DeliveryGeneration,
	}); err == nil {
		t.Fatal("expired worker acknowledged a newer delivery")
	}
	if err := adapter.AckOutboxBatch(ctx, "worker-new", map[string]uint64{
		"fence-record": second[0].DeliveryGeneration,
	}); err != nil {
		t.Fatalf("current worker ACK: %v", err)
	}
}


func TestOutboxStateIndexRejectsDestinationDuplicateWithoutMutation(t *testing.T) {
	snapshot := newBenchmarkOutboxSnapshotV2(3)
	record := &snapshot.Outbox[1]
	from := record.State
	to := ResourceRecoveryTaskConsumerOutboxDelivered
	record.State = to
	entry := ResourceRecoveryTaskConsumerOutboxIndexEntryV1{ID: record.ID, Position: 1}
	snapshot.OutboxIndex.ByState[to] = append(snapshot.OutboxIndex.ByState[to], entry)
	before := cloneResourceRecoveryTaskConsumerOutboxIndexV1(snapshot.OutboxIndex)
	err := applyResourceRecoveryTaskConsumerOutboxStateChangesV1(&snapshot, map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1{
		record.ID: {From: from, To: to},
	})
	if err == nil {
		t.Fatal("accepted a duplicate destination-state entry")
	}
	if !reflect.DeepEqual(snapshot.OutboxIndex, before) {
		t.Fatal("rejected transition mutated the state index")
	}
}
