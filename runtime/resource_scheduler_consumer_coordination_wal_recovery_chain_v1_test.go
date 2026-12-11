package runtime

import (
	"context"
	"testing"
	"time"
)

type anchoredRecoveryTestStoreV1 struct {
	*MemoryResourceRecoveryTaskConsumerCoordinationStoreV2
	commitCalls int
}

func (s *anchoredRecoveryTestStoreV1) CommitWALFenced(
	context.Context,
	ResourceRecoveryTaskConsumerOwnershipToken,
	uint64,
	string,
	[]byte,
) error {
	s.commitCalls++
	return nil
}

func TestRecoverAndCheckpointFromAnchorRejectsSubstitutedAnchorBeforeReplay(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store := &anchoredRecoveryTestStoreV1{MemoryResourceRecoveryTaskConsumerCoordinationStoreV2: NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()}
	prior := ResourceRecoveryTaskConsumerWALCheckpointV1{
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: [32]byte{1},
		CoordinationRevision: 2, CreatedAt: now,
	}
	initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 2,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{"orders": prior},
	}
	seed := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(ctx, 0, seed); err != nil { t.Fatal(err) }
	if err := store.CompareAndSwap(ctx, 1, initial); err != nil { t.Fatal(err) }
	checkpoints, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(store)
	if err != nil { t.Fatal(err) }
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: [32]byte{9},
		CheckpointRevision: 2, SnapshotRevision: 2, ManifestGeneration: 3,
		CreatedAt: now.Add(time.Second),
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: &ResourceRecoveryTaskConsumerWALCommitterV1{Coordination: store},
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			t.Fatal("resolver called before Anchor preflight")
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{}, nil
		},
	}
	frame, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 11, Payload: []byte("next"),
	})
	if err != nil { t.Fatal(err) }
	if _, err := recovery.RecoverAndCheckpointFromAnchor(ctx, "orders", frame, anchor, checkpoints); err == nil {
		t.Fatal("recovery accepted Anchor that differs from authoritative checkpoint")
	}
	if store.commitCalls != 0 { t.Fatalf("replay committed %d effects before rejecting Anchor", store.commitCalls) }
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 2 || got.WALCheckpoints["orders"] != prior {
		t.Fatal("rejected Anchor changed authoritative coordination snapshot")
	}
}


func TestRecoverAndCheckpointFromAnchorRejectsSplitCoordinationStores(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	checkpointStore := &anchoredRecoveryTestStoreV1{
		MemoryResourceRecoveryTaskConsumerCoordinationStoreV2: NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2(),
	}
	replayStore := &anchoredRecoveryTestStoreV1{
		MemoryResourceRecoveryTaskConsumerCoordinationStoreV2: NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2(),
	}
	checkpoints, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(checkpointStore)
	if err != nil { t.Fatal(err) }
	proof := ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: "orders", ThroughSequence: 10, VerifiedFrames: 10,
		WALPrefixHash: [32]byte{1}, CheckpointRevision: 1,
		SnapshotRevision: 1, ProofHash: [32]byte{2},
	}
	anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, 2, nil, now)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: &ResourceRecoveryTaskConsumerWALCommitterV1{Coordination: replayStore},
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			t.Fatal("resolver called with split coordination stores")
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{}, nil
		},
	}
	if _, err := recovery.RecoverAndCheckpointFromAnchor(ctx, "orders", nil, anchor, checkpoints); err == nil {
		t.Fatal("recovery accepted different replay and checkpoint stores")
	}
	if replayStore.commitCalls != 0 { t.Fatal("split-store rejection occurred after replay") }
}
