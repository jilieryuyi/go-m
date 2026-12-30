package runtime

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWALCheckpointChainStoreCommitAnchoredIsAtomic(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	legacy := ResourceRecoveryTaskConsumerWALCheckpointV1{
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: [32]byte{9},
		CoordinationRevision: 1, CreatedAt: now,
	}
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "orders", ThroughSequence: 10, WALPrefixHash: legacy.WALPrefixHash,
		CheckpointRevision: 1, SnapshotRevision: 1, ManifestGeneration: 2,
		CreatedAt: now.Add(time.Second),
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", 13, 10, anchor.AnchorHash, [32]byte{7}, 2, now.Add(2*time.Second),
	)
	if err != nil { t.Fatal(err) }

	initial := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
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
			if err := checkpoints.CommitAnchored(ctx, 1, checkpoint, anchor); err != nil { t.Fatal(err) }
			got, err := store.Load(ctx)
			if err != nil { t.Fatal(err) }
			if got.Revision != 2 { t.Fatalf("revision %d, want 2", got.Revision) }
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
		Revision: 1, Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{}, Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{
			"orders": {StreamID:"orders", ThroughSequence:10, WALPrefixHash:[32]byte{1}, CoordinationRevision:1, CreatedAt:now},
		},
	}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: 1, StreamID:"orders", ThroughSequence:10, WALPrefixHash:[32]byte{2},
		CheckpointRevision:1, SnapshotRevision:1, ManifestGeneration:3, CreatedAt:now.Add(time.Second),
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", 11, 10, anchor.AnchorHash, [32]byte{3}, 2, now.Add(2*time.Second),
	)
	if err != nil { t.Fatal(err) }
	checkpoints, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(store)
	if err != nil { t.Fatal(err) }
	if err := checkpoints.CommitAnchored(ctx, 1, checkpoint, anchor); err == nil {
		t.Fatal("Anchor not matching prior checkpoint was accepted")
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if got.Revision != 1 || got.WALCheckpoints["orders"].WALPrefixHash != [32]byte{1} {
		t.Fatal("rejected checkpoint mutated authoritative snapshot")
	}
}

func TestWALCheckpointChainV1RejectsAnchorWithDifferentFileIdentity(t *testing.T) {
	now := time.Now().UTC()
	path := filepath.Join(t.TempDir(), "orders.wal")
	instanceID := strings.Repeat("b", 64)
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "orders", WALInstanceID: instanceID, WALPath: path,
		ThroughSequence: 10, WALPrefixHash: [32]byte{1},
		CheckpointRevision: 5, SnapshotRevision: 6, ManifestGeneration: 2,
		CreatedAt: now,
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor); err != nil { t.Fatal(err) }
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", 11, 10, anchor.AnchorHash, [32]byte{2}, 7, now.Add(time.Second),
	)
	if err != nil { t.Fatal(err) }
	checkpoint.WALInstanceID = instanceID
	checkpoint.WALPath = path
	if err := ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint); err != nil { t.Fatal(err) }

	substituted := anchor
	substituted.WALPath = filepath.Join(filepath.Dir(path), "replacement.wal")
	substituted.AnchorHash = canonicalWALRetentionAnchorHashV1(substituted)
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(substituted); err != nil { t.Fatal(err) }
	if _, err := VerifyResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint, substituted, nil); err == nil {
		t.Fatal("checkpoint accepted an Anchor for a different WAL file path")
	}
}

func TestCoordinationSnapshotRejectsCheckpointFileIdentityMismatch(t *testing.T) {
	now := time.Now().UTC()
	path := filepath.Join(t.TempDir(), "orders.wal")
	instanceID := strings.Repeat("c", 64)
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", 11, 10, [32]byte{1}, [32]byte{2}, 5, now,
	)
	if err != nil { t.Fatal(err) }
	checkpoint.WALInstanceID = instanceID
	checkpoint.WALPath = path
	stream := ResourceRecoveryTaskConsumerWALStreamV1{
		StreamID: "orders", State: ResourceRecoveryTaskConsumerWALStreamStateActiveV1,
		Generation: 1, WALInstanceID: instanceID, WALPath: filepath.Join(filepath.Dir(path), "replaced.wal"),
		CreatedAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute),
	}
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 5,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALStreams: map[string]ResourceRecoveryTaskConsumerWALStreamV1{"orders": stream},
		WALCheckpointChains: map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1{"orders": checkpoint},
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err == nil {
		t.Fatal("snapshot accepted checkpoint bound to a different WAL path")
	}
}

func TestCoordinationSnapshotAcceptsCheckpointWithMatchingWALFileIdentity(t *testing.T) {
	now := time.Now().UTC()
	path := filepath.Join(t.TempDir(), "orders.wal")
	instanceID := strings.Repeat("d", 64)
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"orders", 11, 10, [32]byte{1}, [32]byte{2}, 5, now,
	)
	if err != nil { t.Fatal(err) }
	checkpoint.WALInstanceID = instanceID
	checkpoint.WALPath = path
	stream := ResourceRecoveryTaskConsumerWALStreamV1{
		StreamID: "orders", State: ResourceRecoveryTaskConsumerWALStreamStateActiveV1,
		Generation: 1, WALInstanceID: instanceID, WALPath: path,
		CreatedAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute),
	}
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 5,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALStreams: map[string]ResourceRecoveryTaskConsumerWALStreamV1{"orders": stream},
		WALCheckpointChains: map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1{"orders": checkpoint},
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		t.Fatalf("snapshot rejected matching WAL file identity: %v", err)
	}
}
