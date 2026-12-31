package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func seedCoordinationOwnershipFixture(t *testing.T, store ResourceRecoveryTaskConsumerCoordinationStore, token ResourceRecoveryTaskConsumerOwnershipToken) {
	t.Helper()
	now := time.Now()
	state := ResourceRecoveryTaskConsumerGroupState{
		GroupID: token.GroupID, Revision: 1, Epoch: token.AssignmentEpoch,
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
			token.ConsumerID: {
				ConsumerID: token.ConsumerID, Generation: token.MemberGeneration,
				JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour),
			},
		},
	}
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshot{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{token.GroupID: state},
		Leases: map[string]ResourceRecoveryTaskEventConsumerLease{
			token.GroupID: {
				GroupID: token.GroupID, ConsumerID: token.ConsumerID,
				Generation: token.LeaseGeneration, ExpiresAt: now.Add(time.Hour), UpdatedAt: now,
			},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(context.Background(), 0, snapshot); err != nil {
		t.Fatalf("seed coordination fixture: %v", err)
	}
}

func TestCoordinationOwnershipAdapterActivationAndFencedEffects(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	token := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "worker-a", TaskID: "task-a",
		AssignmentEpoch: 1, MemberGeneration: 2, LeaseGeneration: 3,
	}
	seedCoordinationOwnershipFixture(t, store, token)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStore(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.ActivateOwnership(ctx, token); err != nil {
		t.Fatal(err)
	}
	if err := adapter.CommitFenced(ctx, token, "effect-1", []byte("result")); err != nil {
		t.Fatal(err)
	}
	if err := adapter.CommitFenced(ctx, token, "effect-1", []byte("result")); err != nil {
		t.Fatalf("idempotent commit failed: %v", err)
	}
	if err := adapter.CommitFenced(ctx, token, "effect-1", []byte("different")); err == nil {
		t.Fatal("effect ID reuse with different bytes was accepted")
	}
	got, ok, err := adapter.GetEffect(ctx, "g", "task-a", "effect-1")
	if err != nil || !ok {
		t.Fatalf("GetEffect = (%v, %v), want effect", got, err)
	}
	if string(got.Payload) != "result" {
		t.Fatalf("payload = %q", got.Payload)
	}
	got.Payload[0] = 'X'
	again, _, err := adapter.GetEffect(ctx, "g", "task-a", "effect-1")
	if err != nil || string(again.Payload) != "result" {
		t.Fatalf("GetEffect did not return detached payload: %q, %v", again.Payload, err)
	}
}

func TestCoordinationOwnershipAdapterFencesOldOwner(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	old := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "worker-a", TaskID: "task",
		AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
	}
	seedCoordinationOwnershipFixture(t, store, old)
	first, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStore(store)
	second, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStore(store)
	next := old
	next.AssignmentEpoch = 2
	if err := first.ActivateOwnership(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := second.ActivateOwnership(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := first.CommitFenced(ctx, old, "late", []byte("stale")); err == nil {
		t.Fatal("old owner committed after new epoch activation")
	}
	if err := second.CommitFenced(ctx, next, "current", []byte("accepted")); err != nil {
		t.Fatal(err)
	}
}

func TestCoordinationOwnershipAdapterConcurrentSameEffectIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	token := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "worker", TaskID: "task",
		AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
	}
	seedCoordinationOwnershipFixture(t, store, token)
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStore(store)
	if err := adapter.ActivateOwnership(ctx, token); err != nil {
		t.Fatal(err)
	}
	const workers = 12
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		go func() { errs <- adapter.CommitFenced(ctx, token, "once", []byte("payload")) }()
	}
	for i := 0; i < workers; i++ {
		if err := <-errs; err != nil {
			t.Errorf("concurrent idempotent commit: %v", err)
		}
	}
	snapshot, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Effects) != 1 {
		t.Fatalf("stored effects = %d, want exactly one", len(snapshot.Effects))
	}
}

func TestCoordinationOwnershipAdapterRejectsInvalidContextAndToken(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStore(store)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := adapter.ActivateOwnership(cancelled, ResourceRecoveryTaskConsumerOwnershipToken{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled activation error = %v", err)
	}
	if err := adapter.ActivateOwnership(context.Background(), ResourceRecoveryTaskConsumerOwnershipToken{}); err == nil {
		t.Fatal("invalid token was accepted")
	}
	if err := adapter.CommitFenced(context.Background(), ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "c", TaskID: "t", AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
	}, "", nil); err == nil {
		t.Fatal("empty effect ID was accepted")
	}
}
