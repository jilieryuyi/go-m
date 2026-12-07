package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

type walCheckpointAckLostStoreV1 struct {
	*MemoryResourceRecoveryTaskConsumerCoordinationStoreV2
	loseNextAck bool
}

func (s *walCheckpointAckLostStoreV1) CompareAndSwap(
	ctx context.Context,
	expected uint64,
	next ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
) error {
	if err := s.MemoryResourceRecoveryTaskConsumerCoordinationStoreV2.CompareAndSwap(ctx, expected, next); err != nil {
		return err
	}
	if s.loseNextAck {
		s.loseNextAck = false
		return errors.New("simulated lost checkpoint CAS acknowledgement")
	}
	return nil
}

func TestWALCheckpointChainStoreRetriesAfterDurableCommitLostAck(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	legacy := ResourceRecoveryTaskConsumerWALCheckpointV1{
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: [32]byte{1},
		CoordinationRevision: 2, CreatedAt: now,
	}
	seed := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 2,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{"orders": legacy},
	}
	base := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	if err := base.CompareAndSwap(ctx, 0, ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}); err != nil { t.Fatal(err) }
	if err := base.CompareAndSwap(ctx, 1, seed); err != nil { t.Fatal(err) }

	store := &walCheckpointAckLostStoreV1{
		MemoryResourceRecoveryTaskConsumerCoordinationStoreV2: base,
		loseNextAck: true,
	}
	checkpoints, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(store)
	if err != nil { t.Fatal(err) }
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: legacy.WALPrefixHash,
		CheckpointRevision: 2, SnapshotRevision: 2, ManifestGeneration: 1,
		CreatedAt: now.Add(time.Second),
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", 11, 10, anchor.AnchorHash, [32]byte{2}, 3, now.Add(2*time.Second),
	)
	if err != nil { t.Fatal(err) }

	if err := checkpoints.CommitAnchored(ctx, 2, checkpoint, anchor); err == nil {
		t.Fatal("first publication should report the simulated lost acknowledgement")
	}
	persisted, err := base.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Revision != 3 || persisted.WALCheckpointChains["orders"] != checkpoint {
		t.Fatalf("checkpoint did not reach durable storage before acknowledgement loss: %+v", persisted)
	}

	// Retry with the original expected revision and exact proof. This is a
	// confirmation of the prior commit, not a second state transition.
	if err := checkpoints.CommitAnchored(ctx, 2, checkpoint, anchor); err != nil {
		t.Fatalf("idempotent publication retry failed: %v", err)
	}
	after, err := base.Load(ctx)
	if err != nil { t.Fatal(err) }
	if after.Revision != 3 || after.WALCheckpointChains["orders"] != checkpoint {
		t.Fatalf("idempotent retry changed the committed checkpoint: %+v", after.WALCheckpointChains["orders"])
	}
}

func TestRecoverAndCheckpointFromAnchorRecognizesPreviouslyPublishedCheckpoint(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store := &anchoredRecoveryTestStoreV1{
		MemoryResourceRecoveryTaskConsumerCoordinationStoreV2: NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2(),
	}
	legacy := ResourceRecoveryTaskConsumerWALCheckpointV1{
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: [32]byte{3},
		CoordinationRevision: 2, CreatedAt: now,
	}
	seed := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(ctx, 0, seed); err != nil { t.Fatal(err) }
	prior := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 2,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{"orders": legacy},
	}
	if err := store.CompareAndSwap(ctx, 1, prior); err != nil { t.Fatal(err) }

	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: legacy.WALPrefixHash,
		CheckpointRevision: 2, SnapshotRevision: 2, ManifestGeneration: 2,
		CreatedAt: now.Add(time.Second),
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	suffix := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 11, Payload: []byte("eleven")},
	)
	through, _, digest, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(
		anchor.ThroughSequence, anchor.AnchorHash, suffix,
	)
	if err != nil { t.Fatal(err) }
	published, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", through, anchor.ThroughSequence, anchor.AnchorHash,
		digest, 3, now.Add(2*time.Second),
	)
	if err != nil { t.Fatal(err) }
	checkpoints, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(store)
	if err != nil { t.Fatal(err) }
	if err := checkpoints.CommitAnchored(ctx, 2, published, anchor); err != nil { t.Fatal(err) }

	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: &ResourceRecoveryTaskConsumerWALCommitterV1{Coordination: store},
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			t.Fatal("resolver must not run when the exact checkpoint is already published")
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{}, nil
		},
	}
	report, err := recovery.RecoverAndCheckpointFromAnchor(ctx, "orders", suffix, anchor, checkpoints)
	if err != nil { t.Fatalf("recognize already-published checkpoint: %v", err) }
	if report.Frames != 1 || report.AlreadyCommitted != 1 || report.Replayed != 0 ||
		report.LastSequence != 11 || report.CheckpointChain == nil || *report.CheckpointChain != published {
		t.Fatalf("unexpected idempotent recovery report: %+v", report)
	}
}
