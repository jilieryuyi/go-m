package runtime

import (
	"context"
	"testing"
	"time"
)

type anchoredRecoveryNoopCommitterV1 struct{ calls int }

func (c *anchoredRecoveryNoopCommitterV1) CommitWALFenced(
	context.Context,
	ResourceRecoveryTaskConsumerOwnershipToken,
	uint64,
	string,
	[]byte,
) error {
	c.calls++
	return nil
}

func TestRecoverAndCheckpointFromAnchorRejectsSubstitutedAnchorBeforeReplay(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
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
	committer := &anchoredRecoveryNoopCommitterV1{}
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: &ResourceRecoveryTaskConsumerWALCommitterV1{Coordination: committer},
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			t.Fatal("resolver called before Anchor preflight")
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{}, nil
		},
	}
	frame, err := EncodeResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 11, Payload: []byte("next"),
	})
	if err != nil { t.Fatal(err) }
	if _, err := recovery.RecoverAndCheckpointFromAnchor(ctx, "orders", frame, anchor, checkpoints); err == nil {
		t.Fatal("recovery accepted Anchor that differs from authoritative checkpoint")
	}
	if committer.calls != 0 { t.Fatalf("replay committed %d effects before rejecting Anchor", committer.calls) }
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 2 || got.WALCheckpoints["orders"] != prior {
		t.Fatal("rejected Anchor changed authoritative coordination snapshot")
	}
}
