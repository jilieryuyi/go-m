package runtime

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"
)

func newV2OwnershipFixture(t testing.TB) (*MemoryResourceRecoveryTaskConsumerCoordinationStoreV2, ResourceRecoveryTaskConsumerOwnershipToken) {
	t.Helper()
	now := time.Now()
	token := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "a", TaskID: "task",
		AssignmentEpoch: 2, MemberGeneration: 3, LeaseGeneration: 4,
	}
	group := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "g", Revision: 2, Epoch: 2,
		Rebalance: &ResourceRecoveryTaskConsumerRebalanceSnapshot{GroupID: "g", Epoch: 2, Phase: ResourceRecoveryTaskConsumerRebalanceCommitted, PendingRevocations: map[string][]string{}, AcknowledgedRevocations: map[string][]string{}, GrantsByConsumer: map[string][]string{}, Assignment: ResourceRecoveryTaskConsumerAssignment{GroupID: "g", Epoch: 2, TasksByConsumer: map[string][]string{"a": {"task"}, "b": {}}}},
		Assignment: ResourceRecoveryTaskConsumerAssignment{
			GroupID: "g", Epoch: 2, TasksByConsumer: map[string][]string{"a": {"task"}, "b": {}},
		},
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
			"a": {ConsumerID: "a", Generation: 3, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
			"b": {ConsumerID: "b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
		},
	}
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{"g": group},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{
			"g": {
				"a": {GroupID: "g", ConsumerID: "a", Generation: 4, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
				"b": {GroupID: "g", ConsumerID: "b", Generation: 1, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
			},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(context.Background(), 0, snapshot); err != nil {
		t.Fatal(err)
	}
	return store, token
}

func TestCoordinationOwnershipAdapterV2FencedEffectAndIdempotency(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := adapter.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	if err := adapter.CommitFenced(ctx, token, "effect", []byte("payload")); err != nil { t.Fatal(err) }
	if err := adapter.CommitFenced(ctx, token, "effect", []byte("payload")); err != nil { t.Fatalf("idempotent commit: %v", err) }
	if err := adapter.CommitFenced(ctx, token, "effect", []byte("changed")); err == nil { t.Fatal("effect ID accepted changed payload") }
	got, ok, err := adapter.GetEffect(ctx, "g", "task", "effect")
	if err != nil || !ok || string(got.Payload) != "payload" { t.Fatalf("GetEffect = %+v, %v, %v", got, ok, err) }
	got.Payload[0] = 'X'
	again, _, err := adapter.GetEffect(ctx, "g", "task", "effect")
	if err != nil || string(again.Payload) != "payload" { t.Fatalf("effect payload is not detached: %q %v", again.Payload, err) }
}

func TestCoordinationOwnershipAdapterV2RejectsStaleLeaseAndAssignment(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	stale := token
	stale.LeaseGeneration++
	if err := adapter.ActivateOwnership(ctx, stale); !errors.Is(err, ErrResourceRecoveryConsumerLeaseLost) { t.Fatalf("stale lease activation = %v", err) }
	stale = token
	stale.AssignmentEpoch--
	if err := adapter.ActivateOwnership(ctx, stale); err == nil { t.Fatal("stale assignment activation accepted") }
	if err := adapter.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	if err := adapter.CommitFenced(ctx, stale, "late", []byte("late")); err == nil { t.Fatal("stale assignment effect accepted") }
}

func TestCoordinationOwnershipAdapterV2FencesOldConsumerAfterHandoff(t *testing.T) {
	ctx := context.Background()
	store, old := newV2OwnershipFixture(t)
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err := adapter.ActivateOwnership(ctx, old); err != nil { t.Fatal(err) }
	if err := adapter.CommitFenced(ctx, old, "before", []byte("accepted")); err != nil { t.Fatal(err) }

	now := time.Now()
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	group := snapshot.Groups["g"]
	group.Revision++
	group.Epoch++
	group.Assignment.Epoch = group.Epoch
	group.Members["b"] = ResourceRecoveryTaskConsumerGroupMember{
		ConsumerID: "b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour),
	}
	group.Assignment.TasksByConsumer = map[string][]string{"b": {"task"}}
	group.Rebalance = &ResourceRecoveryTaskConsumerRebalanceSnapshot{GroupID: "g", Epoch: group.Epoch, Phase: ResourceRecoveryTaskConsumerRebalanceCommitted, PendingRevocations: map[string][]string{}, AcknowledgedRevocations: map[string][]string{}, GrantsByConsumer: map[string][]string{}, Assignment: cloneResourceRecoveryTaskConsumerAssignment(group.Assignment)}
	snapshot.Groups["g"] = group
	snapshot.Leases["g"]["b"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "b", Generation: 2, ExpiresAt: now.Add(time.Hour), UpdatedAt: now,
	}
	next := old
	next.ConsumerID = "b"
	next.AssignmentEpoch = group.Epoch
	next.MemberGeneration = 1
	next.LeaseGeneration = 2
	snapshot.Owners[0] = next
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }
	if err := adapter.CommitFenced(ctx, old, "after", []byte("stale")); err == nil { t.Fatal("old consumer committed after handoff") }
	if err := adapter.CommitFenced(ctx, next, "after", []byte("current")); err != nil { t.Fatalf("new owner commit: %v", err) }
}

func TestCoordinationOwnershipAdapterV2ConcurrentEffectIsSingleRecord(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err := adapter.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	const n = 10
	errs := make(chan error, n)
	for i := 0; i < n; i++ { go func() { errs <- adapter.CommitFenced(ctx, token, "once", []byte("same")) }() }
	for i := 0; i < n; i++ { if err := <-errs; err != nil { t.Errorf("concurrent commit: %v", err) } }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if len(snapshot.Effects) != 1 { t.Fatalf("effects = %d, want 1", len(snapshot.Effects)) }
}

func TestCoordinationOwnershipAdapterV2EffectHistoryValidation(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	adapter, _ := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err := adapter.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	payload := []byte("record")
	if err := adapter.CommitFenced(ctx, token, "effect", payload); err != nil { t.Fatal(err) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if snapshot.Effects[0].PayloadHash != sha256.Sum256(payload) { t.Fatal("effect hash mismatch") }
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil { t.Fatalf("valid v2 snapshot rejected: %v", err) }
}

func TestCoordinationOwnershipAdapterV2CommitWALFencedSequenceAndIdempotency(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := adapter.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }

	if err := adapter.CommitWALFenced(ctx, token, 0, "zero", []byte("zero")); err == nil {
		t.Fatal("zero WAL sequence accepted")
	}
	if err := adapter.CommitWALFenced(ctx, token, 10, "effect-10", []byte("ten")); err != nil { t.Fatal(err) }
	if err := adapter.CommitWALFenced(ctx, token, 10, "effect-10", []byte("ten")); err != nil {
		t.Fatalf("same WAL frame retry was not idempotent: %v", err)
	}
	if err := adapter.CommitWALFenced(ctx, token, 10, "different-id", []byte("duplicate sequence")); err == nil {
		t.Fatal("duplicate WAL sequence accepted for same task")
	}
	if err := adapter.CommitWALFenced(ctx, token, 9, "effect-9", []byte("older")); err == nil {
		t.Fatal("out-of-order WAL sequence accepted")
	}
	if err := adapter.CommitWALFenced(ctx, token, 11, "effect-11", []byte("eleven")); err != nil { t.Fatal(err) }

	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if len(snapshot.Effects) != 2 || snapshot.Effects[0].WALSequence != 10 || snapshot.Effects[1].WALSequence != 11 {
		t.Fatalf("unexpected WAL effect history: %+v", snapshot.Effects)
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil { t.Fatalf("valid WAL effect history rejected: %v", err) }
}

func TestCoordinationOwnershipAdapterV2CommitWALFencedRejectsStaleOwner(t *testing.T) {
	ctx := context.Background()
	store, old := newV2OwnershipFixture(t)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := adapter.ActivateOwnership(ctx, old); err != nil { t.Fatal(err) }

	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	group := snapshot.Groups["g"]
	now := time.Now()
	group.Revision++
	group.Epoch++
	group.Assignment = ResourceRecoveryTaskConsumerAssignment{
		GroupID: "g", Epoch: group.Epoch, TasksByConsumer: map[string][]string{"b": {"task"}},
	}
	group.Rebalance = &ResourceRecoveryTaskConsumerRebalanceSnapshot{
		GroupID: "g", Epoch: group.Epoch, Phase: ResourceRecoveryTaskConsumerRebalanceCommitted,
		PendingRevocations: map[string][]string{}, AcknowledgedRevocations: map[string][]string{},
		GrantsByConsumer: map[string][]string{}, Assignment: cloneResourceRecoveryTaskConsumerAssignment(group.Assignment),
	}
	snapshot.Groups["g"] = group
	snapshot.Leases["g"]["b"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "g", ConsumerID: "b", Generation: 2, ExpiresAt: now.Add(time.Hour), UpdatedAt: now,
	}
	next := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "g", ConsumerID: "b", TaskID: "task", AssignmentEpoch: group.Epoch,
		MemberGeneration: 1, LeaseGeneration: 2,
	}
	snapshot.Owners[0] = next
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }

	if err := adapter.CommitWALFenced(ctx, old, 12, "late", []byte("stale")); err == nil {
		t.Fatal("stale owner committed WAL-backed effect after handoff")
	}
	if err := adapter.ActivateOwnership(ctx, next); err != nil { t.Fatal(err) }
	if err := adapter.CommitWALFenced(ctx, next, 12, "current", []byte("accepted")); err != nil {
		t.Fatalf("current owner WAL commit failed: %v", err)
	}
}


func TestWALCheckpointCommitWritesLegacyAndVersionedIdentityInOneRevision(t *testing.T) {
	ctx := context.Background()
	store, _ := newV2OwnershipFixture(t)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := adapter.commitWALCheckpoint(ctx, "stream-atomic", 4, [32]byte{7}); err != nil { t.Fatal(err) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	legacy, ok := snapshot.WALCheckpoints["stream-atomic"]
	if !ok { t.Fatal("legacy checkpoint missing") }
	versioned, ok := snapshot.WALCheckpointChains["stream-atomic"]
	if !ok { t.Fatal("versioned checkpoint missing") }
	if snapshot.Revision != legacy.CoordinationRevision || snapshot.Revision != versioned.CoordinationRevision {
		t.Fatalf("checkpoint and snapshot revisions differ: snapshot=%d legacy=%d versioned=%d", snapshot.Revision, legacy.CoordinationRevision, versioned.CoordinationRevision)
	}
	if legacy.WALPrefixHash != versioned.ChainDigest || legacy.ThroughSequence != versioned.ThroughSequence {
		t.Fatalf("checkpoint identities diverged: legacy=%+v versioned=%+v", legacy, versioned)
	}
}


func TestWALCheckpointCommitBackfillsVersionedIdentityForLegacySnapshot(t *testing.T) {
	ctx := context.Background()
	store, _ := newV2OwnershipFixture(t)
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	created := time.Now().UTC()
	legacy := ResourceRecoveryTaskConsumerWALCheckpointV1{
		StreamID:"legacy-stream", ThroughSequence:6, WALPrefixHash:[32]byte{8},
		CoordinationRevision:snapshot.Revision, CreatedAt:created,
	}
	snapshot.WALCheckpoints = map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{"legacy-stream":legacy}
	expected := snapshot.Revision
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, expected, snapshot); err != nil { t.Fatal(err) }
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := adapter.commitWALCheckpoint(ctx, "legacy-stream", 6, legacy.WALPrefixHash); err != nil { t.Fatal(err) }
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	versioned, ok := got.WALCheckpointChains["legacy-stream"]
	if !ok { t.Fatal("legacy checkpoint retry did not backfill versioned identity") }
	if versioned.CoordinationRevision != legacy.CoordinationRevision || !versioned.CreatedAt.Equal(legacy.CreatedAt) {
		t.Fatalf("backfill changed checkpoint provenance: %+v legacy=%+v", versioned, legacy)
	}
}
