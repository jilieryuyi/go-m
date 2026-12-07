package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestWALCheckpointChainStoreCommitAnchoredIsAtomic(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	legacy := ResourceRecoveryTaskConsumerWALCheckpointV1{
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: [32]byte{9},
		CoordinationRevision: 4, CreatedAt: now,
	}
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: legacy.WALPrefixHash,
		CheckpointRevision: 4, SnapshotRevision: 4, ManifestGeneration: 2,
		CreatedAt: now.Add(time.Second),
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", 13, 10, anchor.AnchorHash, [32]byte{7}, 5, now.Add(2*time.Second),
	)
	if err != nil { t.Fatal(err) }

	initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 4,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{"orders": legacy},
	}
	for name, store := range map[string]ResourceRecoveryTaskConsumerCoordinationStoreV2{
		"memory": NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2(),
		"file": func() ResourceRecoveryTaskConsumerCoordinationStoreV2 {
			s, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(filepath.Join(t.TempDir(), "coordination.json"))
			if err != nil { t.Fatal(err) }
			return s
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
			checkpoints, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(store)
			if err != nil { t.Fatal(err) }
			if err := checkpoints.CommitAnchored(ctx, 4, checkpoint, anchor); err != nil { t.Fatal(err) }
			got, err := store.Load(ctx)
			if err != nil { t.Fatal(err) }
			if got.Revision != 5 { t.Fatalf("revision %d, want 5", got.Revision) }
			if _, ok := got.WALCheckpoints["orders"]; ok { t.Fatal("legacy checkpoint remains beside anchored checkpoint") }
			persisted, ok := got.WALCheckpointChains["orders"]
			if !ok || persisted != checkpoint { t.Fatalf("anchored checkpoint not persisted: %+v", persisted) }
			loaded, found, err := checkpoints.Load(ctx, "orders")
			if err != nil || !found || loaded != checkpoint { t.Fatalf("load checkpoint = %+v, %v, %v", loaded, found, err) }
		})
	}
}

func TestWALCheckpointChainStoreRejectsAnchorNotMatchingPriorCheckpoint(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 2, Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{}, Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{
			"orders": {StreamID:"orders", ThroughSequence:10, WALPrefixHash:[32]byte{1}, CoordinationRevision:2, CreatedAt:now},
		},
	}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: 1, StreamID:"orders", ThroughSequence:10, WALPrefixHash:[32]byte{2},
		CheckpointRevision:2, SnapshotRevision:2, ManifestGeneration:3, CreatedAt:now.Add(time.Second),
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", 11, 10, anchor.AnchorHash, [32]byte{3}, 3, now.Add(2*time.Second),
	)
	if err != nil { t.Fatal(err) }
	checkpoints, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(store)
	if err != nil { t.Fatal(err) }
	if err := checkpoints.CommitAnchored(ctx, 2, checkpoint, anchor); err == nil {
		t.Fatal("Anchor not matching prior checkpoint was accepted")
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 2 || got.WALCheckpoints["orders"].WALPrefixHash != [32]byte{1} {
		t.Fatal("rejected checkpoint mutated authoritative snapshot")
	}
}
