package runtime

import (
	"context"
	"fmt"
	"strings"
	"crypto/sha256"
	"testing"
	"time"
)

func TestCoordinationSnapshotV1MigrationPreservesLeaseOwnerAndEffects(t *testing.T) {
	now := time.Now()
	payload := []byte("persisted-result")
	token := ResourceRecoveryTaskConsumerOwnershipToken{
		GroupID: "group-a", ConsumerID: "worker-a", TaskID: "task-a",
		AssignmentEpoch: 3, MemberGeneration: 2, LeaseGeneration: 7,
	}
	v1 := ResourceRecoveryTaskConsumerCoordinationSnapshot{
		Revision: 19,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
			"group-a": {
				GroupID: "group-a", Revision: 4, Epoch: 3, UpdatedAt: now,
				Assignment: ResourceRecoveryTaskConsumerAssignment{
					GroupID: "group-a", Epoch: 3,
					TasksByConsumer: map[string][]string{"worker-a": {"task-a"}},
				},
				Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
					"worker-a": {ConsumerID: "worker-a", Generation: 2, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
				},
			},
		},
		Leases: map[string]ResourceRecoveryTaskEventConsumerLease{
			"group-a": {GroupID: "group-a", ConsumerID: "worker-a", Generation: 7, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{token},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{{
			GroupID: "group-a", TaskID: "task-a", EffectID: "effect-a",
			ConsumerID: "worker-a", AssignmentEpoch: 3, MemberGeneration: 2, LeaseGeneration: 7,
			Payload: payload, PayloadHash: sha256.Sum256(payload), CommittedAt: now,
		}},
	}
	v2, err := MigrateResourceRecoveryTaskConsumerCoordinationSnapshotV1(v1)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Revision != v1.Revision {
		t.Fatalf("revision = %d, want %d", v2.Revision, v1.Revision)
	}
	if got := v2.Leases["group-a"]["worker-a"]; got.Generation != 7 || got.ConsumerID != "worker-a" {
		t.Fatalf("migrated lease = %+v", got)
	}
	if len(v2.Owners) != 1 || len(v2.Effects) != 1 || v2.Effects[0].EffectID != "effect-a" {
		t.Fatalf("migration lost owner/effect history: owners=%d effects=%d", len(v2.Owners), len(v2.Effects))
	}
	v2.Effects[0].Payload[0] = 'X'
	if v1.Effects[0].Payload[0] != 'p' {
		t.Fatal("migration payload aliases v1 source")
	}
	v2.Effects[0].Payload[0] = 'p'
	v2.Leases["group-a"]["worker-b"] = ResourceRecoveryTaskEventConsumerLease{
		GroupID: "group-a", ConsumerID: "worker-b", Generation: 1,
		ExpiresAt: now.Add(time.Hour), UpdatedAt: now,
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(v2); err != nil {
		t.Fatalf("v2 multi-consumer lease snapshot rejected: %v", err)
	}
}

func TestCoordinationSnapshotV1MigrationRejectsInvalidSource(t *testing.T) {
	_, err := MigrateResourceRecoveryTaskConsumerCoordinationSnapshotV1(
		ResourceRecoveryTaskConsumerCoordinationSnapshot{},
	)
	if err == nil {
		t.Fatal("invalid v1 snapshot was migrated")
	}
}

func TestCoordinationSnapshotV2ValidationRejectsOwnerWithoutMatchingLease(t *testing.T) {
	now := time.Now()
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
			"g": {
				GroupID: "g", Revision: 1, Epoch: 1,
				Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
					"worker": {ConsumerID: "worker", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
				},
			},
		},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{{
			GroupID: "g", ConsumerID: "worker", TaskID: "task",
			AssignmentEpoch: 1, MemberGeneration: 1, LeaseGeneration: 1,
		}},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err == nil {
		t.Fatal("owner without consumer lease was accepted")
	}
}

func TestCoordinationSnapshotV2CloneDetachesNestedMaps(t *testing.T) {
	now := time.Now()
	in := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{
			"g": {"worker": {GroupID: "g", ConsumerID: "worker", Generation: 1, ExpiresAt: now}},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	out := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(in)
	delete(out.Leases["g"], "worker")
	if _, ok := in.Leases["g"]["worker"]; !ok {
		t.Fatal("clone shares nested lease map")
	}
}

func TestCoordinationSnapshotV2RejectsDuplicateWALSequencePerTask(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := adapter.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	if err := adapter.CommitWALFenced(ctx, token, 5, "one", []byte("one")); err != nil { t.Fatal(err) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	duplicate := cloneResourceRecoveryTaskConsumerFencedEffect(snapshot.Effects[0])
	duplicate.EffectID = "two"
	snapshot.Effects = append(snapshot.Effects, duplicate)
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err == nil {
		t.Fatal("snapshot with duplicate WAL sequence for one task was accepted")
	}
}

func TestCoordinationSnapshotV2RejectsCheckpointBeyondSnapshotRevision(t *testing.T) {
	now := time.Now()
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 4,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{
			"stream": {
				StreamID:"stream", ThroughSequence:8, WALPrefixHash:sha256.Sum256([]byte("prefix")),
				CoordinationRevision:5, CreatedAt:now,
			},
		},
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err == nil {
		t.Fatal("checkpoint from a future coordination revision was accepted")
	}
}


func TestCoordinationSnapshotV2VersionedWALCheckpointCloneAndValidation(t *testing.T) {
	now := time.Now().UTC()
	legacy := ResourceRecoveryTaskConsumerWALCheckpointV1{
		StreamID: "stream-a", ThroughSequence: 10, WALPrefixHash: [32]byte{1},
		CoordinationRevision: 2, CreatedAt: now,
	}
	versioned, err := NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1(
		legacy.StreamID, legacy.ThroughSequence, legacy.WALPrefixHash,
		legacy.CoordinationRevision, legacy.CreatedAt,
	)
	if err != nil { t.Fatal(err) }
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 3,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{"stream-a": legacy},
		WALCheckpointChains: map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1{"stream-a": versioned},
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil { t.Fatal(err) }
	cloned := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
	delete(cloned.WALCheckpointChains, "stream-a")
	if _, ok := snapshot.WALCheckpointChains["stream-a"]; !ok { t.Fatal("clone shares versioned checkpoint map") }
	snapshot.WALCheckpointChains["stream-a"] = versioned
	snapshot.WALCheckpointChains["stream-a"] = ResourceRecoveryTaskConsumerWALCheckpointChainV1{
		Version: versioned.Version, StreamID: versioned.StreamID,
		DigestAlgorithm: versioned.DigestAlgorithm, ThroughSequence: versioned.ThroughSequence,
		ChainDigest: [32]byte{9}, CoordinationRevision: versioned.CoordinationRevision, CreatedAt: versioned.CreatedAt,
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err == nil {
		t.Fatal("divergent legacy and versioned checkpoint representations accepted")
	}
}

func TestWALCheckpointLegacyMigrationPreservesIdentity(t *testing.T) {
	now := time.Now().UTC()
	legacy := map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{
		"stream": {StreamID:"stream", ThroughSequence:21, WALPrefixHash:[32]byte{3}, CoordinationRevision:8, CreatedAt:now},
	}
	migrated, err := MigrateResourceRecoveryTaskConsumerWALCheckpointsV1(legacy)
	if err != nil { t.Fatal(err) }
	got := migrated["stream"]
	if got.ThroughSequence != 21 || got.ChainDigest != legacy["stream"].WALPrefixHash ||
		got.CoordinationRevision != 8 || !got.CreatedAt.Equal(now) {
		t.Fatalf("migration changed checkpoint identity: %+v", got)
	}
	legacy["bad"] = ResourceRecoveryTaskConsumerWALCheckpointV1{StreamID:"other", ThroughSequence:1, WALPrefixHash:[32]byte{1}, CoordinationRevision:1, CreatedAt:now}
	if _, err := MigrateResourceRecoveryTaskConsumerWALCheckpointsV1(legacy); err == nil {
		t.Fatal("mismatched legacy checkpoint key accepted")
	}
}

func TestCoordinationSnapshotV2RejectsNonCanonicalLegacyWALCheckpointStreamIDs(t *testing.T) {
	now := time.Now().UTC()
	for _, streamID := range []string{
		" leading", "trailing ", "control\x00byte", string([]byte{0xff}), strings.Repeat("s", resourceRecoveryTaskConsumerWALStreamIDMaxBytesV1+1),
	} {
		t.Run(fmt.Sprintf("%q", streamID), func(t *testing.T) {
			snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
				Revision: 1,
				Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
				Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
				Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
				Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
				WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{
					streamID: {
						StreamID: streamID, ThroughSequence: 1, WALPrefixHash: [32]byte{1},
						CoordinationRevision: 1, CreatedAt: now,
					},
				},
			}
			if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err == nil {
				t.Fatal("non-canonical legacy WAL checkpoint stream ID was accepted")
			}
		})
	}
}

