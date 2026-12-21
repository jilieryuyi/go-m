package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func encodeWALRecoveryFramesForTest(t *testing.T, frames ...ResourceRecoveryTaskConsumerWALFrameV1) []byte {
	t.Helper()
	var data []byte
	for _, frame := range frames {
		encoded, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(frame)
		if err != nil { t.Fatal(err) }
		data = append(data, encoded...)
	}
	return data
}

func TestWALRecoveryV1ReplaysMissingFramesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(
		&testWALAppenderV1{}, coordination,
	)
	if err != nil { t.Fatal(err) }

	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"effect-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("two")},
	)
	report, err := recovery.RecoverBytes(ctx, data)
	if err != nil { t.Fatal(err) }
	if report.Frames != 2 || report.Replayed != 2 || report.AlreadyCommitted != 0 || report.LastSequence != 2 {
		t.Fatalf("unexpected first recovery report: %+v", report)
	}
	report, err = recovery.RecoverBytes(ctx, data)
	if err != nil { t.Fatal(err) }
	if report.Frames != 2 || report.Replayed != 0 || report.AlreadyCommitted != 2 || report.LastSequence != 2 {
		t.Fatalf("unexpected idempotent recovery report: %+v", report)
	}
	for sequence, id := range map[uint64]string{1:"effect-1", 2:"effect-2"} {
		effect, ok, err := coordination.GetWALCommit(ctx, token.GroupID, token.TaskID, sequence)
		if err != nil || !ok || effect.EffectID != id { t.Fatalf("sequence %d effect=%+v ok=%v err=%v", sequence, effect, ok, err) }
	}
}

func TestWALRecoveryV1RejectsCorruptTailBeforeAnyCommit(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"effect"}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("good")})
	data = append(data, 0x47, 0x4d, 0x57)
	if _, err := recovery.RecoverBytes(ctx, data); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
		t.Fatalf("corrupt tail error=%v", err)
	}
	if _, found, err := coordination.GetWALCommit(ctx, token.GroupID, token.TaskID, 1); err != nil || found {
		t.Fatalf("valid prefix was committed despite invalid tail: found=%v err=%v", found, err)
	}
}

func TestWALRecoveryV1RejectsCommittedSequencePayloadConflict(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	if err := coordination.CommitWALFenced(ctx, token, 1, "original", []byte("original-payload")); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"different"}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("different-payload")})
	if _, err := recovery.RecoverBytes(ctx, data); err == nil { t.Fatal("conflicting committed WAL sequence was accepted") }
}

type testWALAppenderV1 struct { sequence uint64 }
func (a *testWALAppenderV1) Append([]byte) (uint64, error) { a.sequence++; return a.sequence, nil }

func TestWALRecoveryV1CommitsAndVerifiesCheckpoint(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"checkpoint-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("two")},
	)
	report, err := recovery.RecoverAndCheckpoint(ctx, "stream-a", data)
	if err != nil { t.Fatal(err) }
	if report.Checkpoint == nil || report.Checkpoint.ThroughSequence != 2 || report.Checkpoint.CoordinationRevision == 0 {
		t.Fatalf("checkpoint missing or incomplete: %+v", report.Checkpoint)
	}
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if report.Checkpoint.CoordinationRevision != snapshot.Revision {
		t.Fatalf("checkpoint revision=%d snapshot revision=%d", report.Checkpoint.CoordinationRevision, snapshot.Revision)
	}
	second, err := recovery.RecoverAndCheckpoint(ctx, "stream-a", data)
	if err != nil { t.Fatal(err) }
	if second.Checkpoint == nil || second.Checkpoint.WALPrefixHash != report.Checkpoint.WALPrefixHash {
		t.Fatalf("idempotent checkpoint differs: first=%+v second=%+v", report.Checkpoint, second.Checkpoint)
	}
}

func TestWALRecoveryV1CheckpointSurvivesFileCoordinationRestart(t *testing.T) {
	ctx := context.Background()
	memory, token := newV2OwnershipFixture(t)
	initial, err := memory.Load(ctx)
	if err != nil { t.Fatal(err) }
	path := filepath.Join(t.TempDir(), "coordination.json")
	fileStore, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	if err := fileStore.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(fileStore)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"persisted-checkpoint"}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:17, Payload:[]byte("durable")})
	report, err := recovery.RecoverAndCheckpoint(ctx, "stream-persisted", data)
	if err != nil { t.Fatal(err) }

	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	reopenedOwnership, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(reopened)
	if err != nil { t.Fatal(err) }
	checkpoint, ok, err := reopenedOwnership.GetWALCheckpoint(ctx, "stream-persisted")
	if err != nil || !ok { t.Fatalf("reopened checkpoint missing: ok=%v err=%v", ok, err) }
	if checkpoint.ThroughSequence != 17 || checkpoint.WALPrefixHash != report.Checkpoint.WALPrefixHash {
		t.Fatalf("reopened checkpoint=%+v report=%+v", checkpoint, report.Checkpoint)
	}
}

func TestWALRecoveryV1ResumesAfterVerifiedCheckpoint(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	resolved := make([]uint64, 0)
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			resolved = append(resolved, frame.Sequence)
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"incremental-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	first := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")})
	if _, err := recovery.RecoverAndCheckpoint(ctx, "incremental-stream", first); err != nil { t.Fatal(err) }
	second := append(append([]byte(nil), first...), encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("two")})...)
	report, err := recovery.RecoverAndCheckpoint(ctx, "incremental-stream", second)
	if err != nil { t.Fatal(err) }
	if report.Frames != 2 || report.AlreadyCommitted != 1 || report.Replayed != 1 || report.LastSequence != 2 {
		t.Fatalf("unexpected incremental report: %+v", report)
	}
	if len(resolved) != 2 || resolved[0] != 1 || resolved[1] != 2 {
		t.Fatalf("unexpected resolver calls: %v", resolved)
	}
}

func TestWALRecoveryV1RejectsChangedCheckpointedPrefix(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"prefix-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	first := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")})
	if _, err := recovery.RecoverAndCheckpoint(ctx, "prefix-stream", first); err != nil { t.Fatal(err) }
	changed := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("tampered")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("two")},
	)
	if _, err := recovery.RecoverAndCheckpoint(ctx, "prefix-stream", changed); err == nil {
		t.Fatal("changed checkpointed WAL prefix was accepted")
	}
	if _, found, err := coordination.GetWALCommit(ctx, token.GroupID, token.TaskID, 2); err != nil || found {
		t.Fatalf("frame after changed prefix was replayed: found=%v err=%v", found, err)
	}
}

func TestWALRecoveryV1BuildsReadOnlyRetentionProof(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"retention-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("two")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence:3, Payload:[]byte("three")},
	)
	if _, err := recovery.RecoverAndCheckpoint(ctx, "retention-stream", data); err != nil { t.Fatal(err) }
	proof, err := recovery.BuildRetentionProof(ctx, "retention-stream", data)
	if err != nil { t.Fatal(err) }
	if proof.ThroughSequence != 3 || proof.VerifiedFrames != 3 || proof.CheckpointRevision == 0 || proof.SnapshotRevision < proof.CheckpointRevision || proof.ProofHash == ([32]byte{}) {
		t.Fatalf("invalid retention proof: %+v", proof)
	}
	// Proof construction is read-only and deterministic for the same
	// coordination revision and WAL prefix.
	again, err := recovery.BuildRetentionProof(ctx, "retention-stream", data)
	if err != nil { t.Fatal(err) }
	if again.ProofHash != proof.ProofHash { t.Fatalf("proof hash changed: %x != %x", again.ProofHash, proof.ProofHash) }
}

func TestWALRecoveryV1RetentionProofRejectsMissingCoordinationEffect(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token:token, EffectID:"missing-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")})
	if _, err := recovery.RecoverAndCheckpoint(ctx, "missing-stream", data); err != nil { t.Fatal(err) }

	snapshot, err := coordination.LoadSnapshot(ctx)
	if err != nil { t.Fatal(err) }
	snapshot.Effects = nil
	snapshot.Revision++
	if err := store.CompareAndSwap(ctx, snapshot.Revision-1, snapshot); err != nil { t.Fatal(err) }
	if _, err := recovery.BuildRetentionProof(ctx, "missing-stream", data); err == nil {
		t.Fatal("retention proof accepted a checkpoint whose authoritative effect was missing")
	}
}


func TestWALRecoveryV1RetentionProofRejectsSequenceGap(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "gap-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 3, Payload: []byte("three")},
	)
	if _, err := recovery.RecoverAndCheckpoint(ctx, "gap-stream", data); err != nil {
		t.Fatalf("checkpoint setup failed: %v", err)
	}
	if _, err := recovery.BuildRetentionProof(ctx, "gap-stream", data); err == nil {
		t.Fatal("retention proof accepted a WAL prefix with a sequence gap")
	}
}


func TestWALRecoveryV1BuildsRetentionProofFromPersistedAnchorSuffix(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "anchored-" + string(rune('0'+frame.Sequence))}, nil
		},
	}

	// Establish the first, legacy-compatible checkpoint and derive the durable
	// retention Anchor from its exact committed prefix.
	prefix := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("one")},
	)
	if _, err := recovery.RecoverAndCheckpoint(ctx, "anchored-proof-stream", prefix); err != nil { t.Fatal(err) }
	firstProof, err := recovery.BuildRetentionProof(ctx, "anchored-proof-stream", prefix)
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(firstProof, 2, nil, now)
	if err != nil { t.Fatal(err) }

	// The original prefix is intentionally not supplied to the anchored proof
	// builder. Only newly committed suffix frames are retained and verified.
	suffix := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 2, Payload: []byte("two")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 3, Payload: []byte("three")},
	)
	if err := coordination.CommitWALFenced(ctx, token, 2, "anchored-2", []byte("two")); err != nil { t.Fatal(err) }
	if err := coordination.CommitWALFenced(ctx, token, 3, "anchored-3", []byte("three")); err != nil { t.Fatal(err) }

	through, count, digest, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(
		anchor.ThroughSequence, anchor.AnchorHash, suffix,
	)
	if err != nil { t.Fatal(err) }
	if through != 3 || count != 2 { t.Fatalf("suffix through/count=%d/%d, want 3/2", through, count) }
	snapshot, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	chainCheckpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"anchored-proof-stream", through, anchor.ThroughSequence, anchor.AnchorHash,
		digest, snapshot.Revision+1, now.Add(time.Second),
	)
	if err != nil { t.Fatal(err) }
	chainStore, err := NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(store)
	if err != nil { t.Fatal(err) }
	if err := chainStore.CommitAnchored(ctx, snapshot.Revision, chainCheckpoint, anchor); err != nil {
		t.Fatalf("commit anchored suffix checkpoint: %v", err)
	}

	proof, err := recovery.BuildRetentionProofFromAnchor(ctx, "anchored-proof-stream", suffix, anchor)
	if err != nil { t.Fatalf("build proof from retained suffix without old prefix: %v", err) }
	if proof.ThroughSequence != 3 || proof.VerifiedFrames != 2 ||
		proof.CheckpointRevision != chainCheckpoint.CoordinationRevision ||
		proof.SnapshotRevision < proof.CheckpointRevision || proof.ProofHash == ([32]byte{}) {
		t.Fatalf("invalid anchored suffix proof: %+v", proof)
	}
	again, err := recovery.BuildRetentionProofFromAnchor(ctx, "anchored-proof-stream", suffix, anchor)
	if err != nil { t.Fatal(err) }
	if again.ProofHash != proof.ProofHash {
		t.Fatalf("anchored proof is not deterministic: %x != %x", again.ProofHash, proof.ProofHash)
	}
}

// TestWALSegmentRetentionProofRejectsMismatchedCommitterStream protects the
// stream binding before a segment manifest or file is consulted.
func TestWALSegmentRetentionProofRejectsMismatchedCommitterStream(t *testing.T) {
	ctx := context.Background()
	store, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
	if err != nil {
		t.Fatal(err)
	}
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(&testWALAppenderV1{}, coordination)
	if err != nil {
		t.Fatal(err)
	}
	committer.StreamID = "stream-b"
	manifestStore, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(t.TempDir(), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "effect"}, nil
		},
	}

	_, err = recovery.BuildSegmentRetentionProof(ctx, "stream-a", manifestStore, t.TempDir(), "segment-a")
	const want = "WAL committer stream ID \"stream-b\" does not match segment proof stream \"stream-a\""
	if err == nil || err.Error() != want {
		t.Fatalf("BuildSegmentRetentionProof error = %v, want %q", err, want)
	}
}

func TestWALSegmentRetentionProofV1VerifiesSealedStreamAgainstCheckpoint(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	manifestStore, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	frames := []ResourceRecoveryTaskConsumerWALFrameV1{
		{Sequence: 1, Payload: []byte("segment-one")},
		{Sequence: 2, Payload: []byte("segment-two")},
	}
	data := encodeWALRecoveryFramesForTest(t, frames...)
	segment, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "sealed-1", "sealed-1.wal", data)
	if err != nil { t.Fatal(err) }
	manifest, err := manifestStore.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{segment}
	manifest.ActiveSegmentID = "active-3"
	manifest.ActiveFileName = "active-3.wal"
	manifest.ActiveFirstSequence = 3
	if err := manifestStore.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }

	coordinationStore, token := newV2OwnershipFixture(t)
	coordination, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(coordinationStore)
	if err != nil { t.Fatal(err) }
	if err := coordination.ActivateOwnership(ctx, token); err != nil { t.Fatal(err) }
	activeWAL, err := OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(filepath.Join(dir, "active-3.wal"), 2)
	if err != nil { t.Fatal(err) }
	defer activeWAL.Close()
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(activeWAL, coordination, "proof-stream")
	if err != nil { t.Fatal(err) }
	recovery := &ResourceRecoveryTaskConsumerWALRecoveryV1{
		Committer: committer,
		Resolver: func(frame ResourceRecoveryTaskConsumerWALFrameV1) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error) {
			return ResourceRecoveryTaskConsumerWALReplayTargetV1{Token: token, EffectID: "proof-" + string(rune('0'+frame.Sequence))}, nil
		},
	}
	if _, err := recovery.RecoverAndCheckpoint(ctx, "proof-stream", data); err != nil { t.Fatal(err) }
	proof, err := recovery.BuildSegmentRetentionProof(ctx, "proof-stream", manifestStore, dir, segment.ID)
	if err != nil { t.Fatalf("BuildSegmentRetentionProof: %v", err) }
	if proof.StreamID != "proof-stream" || proof.SegmentID != segment.ID ||
		proof.ManifestGeneration != manifest.Generation || proof.FirstSequence != 1 || proof.LastSequence != 2 ||
		proof.FrameCount != 2 || proof.SegmentSHA256 != segment.SHA256 ||
		proof.CheckpointRevision == 0 || proof.SnapshotRevision < proof.CheckpointRevision || proof.ProofHash == ([32]byte{}) {
		t.Fatalf("invalid segment retention proof: %+v", proof)
	}
}
