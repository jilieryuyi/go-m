package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func retentionProofForTransitionTestV1(intent ResourceRecoveryTaskConsumerWALRetentionIntentV1) ResourceRecoveryTaskConsumerWALRetentionProofV1 {
	return ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: intent.StreamID,
		ThroughSequence: intent.CheckpointThroughSequence,
		VerifiedFrames: 2,
		WALPrefixHash: [32]byte{7},
		CheckpointRevision: intent.CheckpointRevision,
		SnapshotRevision: intent.SnapshotRevision,
		ProofHash: intent.ProofHash,
	}
}

func TestWALManifestRetentionCASV1RequiresFenceAndMatchingProof(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	current, intent := retentionManifestForTransitionTestV1()
	if err := store.persist(current); err != nil { t.Fatal(err) }
	next := current
	next.Generation++
	next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
	proof := retentionProofForTransitionTestV1(intent)

	if err := store.CompareAndSwapRetention(ctx, current.Generation, next, intent, proof); err == nil {
		t.Fatal("retention CAS succeeded without a retention fence")
	}
	fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
	if err != nil { t.Fatal(err) }
	defer fence.release()

	mismatch := proof
	mismatch.ProofHash[0] ^= 0xff
	if err := store.CompareAndSwapRetention(ctx, current.Generation, next, intent, mismatch); err == nil {
		t.Fatal("retention CAS accepted a mismatched proof")
	}
	if err := store.CompareAndSwapRetention(ctx, current.Generation, next, intent, proof); err != nil {
		t.Fatalf("valid proof-bound retention CAS failed: %v", err)
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(got, next) { t.Fatalf("manifest mismatch after retention CAS: got=%+v want=%+v", got, next) }
}

func TestWALManifestRetentionCASV1RejectsStaleGenerationAndAdvancedIntent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	current, intent := retentionManifestForTransitionTestV1()
	if err := store.persist(current); err != nil { t.Fatal(err) }
	next := current
	next.Generation++
	next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
	fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
	if err != nil { t.Fatal(err) }
	defer fence.release()
	proof := retentionProofForTransitionTestV1(intent)

	if err := store.CompareAndSwapRetention(ctx, current.Generation+1, next, intent, proof); err == nil {
		t.Fatal("retention CAS accepted stale expected generation")
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1
	if err := store.CompareAndSwapRetention(ctx, current.Generation, next, intent, proof); err == nil {
		t.Fatal("retention CAS accepted an already advanced intent")
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(got, current) { t.Fatal("rejected retention CAS mutated manifest") }
}

func TestWALManifestRetentionCASV1PropagatesCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	current, intent := retentionManifestForTransitionTestV1()
	next := current
	next.Generation++
	next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
	fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
	if err != nil { t.Fatal(err) }
	defer fence.release()
	err = store.CompareAndSwapRetention(ctx, current.Generation, next, intent, retentionProofForTransitionTestV1(intent))
	if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
	if _, err := os.Stat(filepath.Join(dir, ".wal-retention.lock")); err != nil { t.Fatalf("test fence disappeared: %v", err) }
}

 
func TestWALManifestRetentionCASV1RejectsManifestDigestMismatch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	current, intent := retentionManifestForTransitionTestV1()
	if err := store.persist(current); err != nil { t.Fatal(err) }
	next := current
	next.Generation++
	next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
	sourceHash, err := WALManifestDigestV1(current)
	if err != nil { t.Fatal(err) }
	targetHash, err := WALManifestDigestV1(next)
	if err != nil { t.Fatal(err) }
	intent.SourceManifestHash, intent.TargetManifestHash = sourceHash, targetHash
	fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
	if err != nil { t.Fatal(err) }
	defer fence.release()
	proof := retentionProofForTransitionTestV1(intent)

	badSource := intent
	badSource.SourceManifestHash[0] ^= 0xff
	if err := store.CompareAndSwapRetention(ctx, current.Generation, next, badSource, proof); err == nil {
		t.Fatal("retention CAS accepted mismatched source Manifest digest")
	}
	badTarget := intent
	badTarget.TargetManifestHash[0] ^= 0xff
	if err := store.CompareAndSwapRetention(ctx, current.Generation, next, badTarget, proof); err == nil {
		t.Fatal("retention CAS accepted mismatched target Manifest digest")
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(got, current) { t.Fatal("digest mismatch rejection mutated current Manifest") }
}


func TestWALManifestRetentionCASV1PropagatesLockReleaseDirectorySyncFailure(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	current, intent := retentionManifestForTransitionTestV1()
	if err := store.persist(current); err != nil { t.Fatal(err) }
	next := current
	next.Generation++
	next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
	fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
	if err != nil { t.Fatal(err) }
	defer fence.release()

	releaseErr := errors.New("injected retention lock release directory sync failure")
	syncCalls := 0
	store.lockDirectorySync = func(string) error {
		syncCalls++
		if syncCalls == 2 { return releaseErr }
		return nil
	}
	err = store.CompareAndSwapRetention(ctx, current.Generation, next, intent, retentionProofForTransitionTestV1(intent))
	if !errors.Is(err, releaseErr) {
		t.Fatalf("retention CAS error=%v, want lock release sync failure", err)
	}
	if syncCalls != 2 { t.Fatalf("lock directory sync calls=%d, want acquisition and release", syncCalls) }
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(got, next) {
		t.Fatalf("retention manifest was not installed despite reported release error: got=%+v want=%+v", got, next)
	}
}

func TestWALManifestRetentionCASV1PreservesPrimaryAndLockReleaseErrors(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	current, intent := retentionManifestForTransitionTestV1()
	if err := store.persist(current); err != nil { t.Fatal(err) }
	next := current
	next.Generation++
	next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
	fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
	if err != nil { t.Fatal(err) }
	defer fence.release()

	persistErr := errors.New("injected retention manifest persistence failure")
	releaseErr := errors.New("injected retention lock release sync failure after persistence error")
	store.persist = func(ResourceRecoveryTaskConsumerWALManifestV1) error { return persistErr }
	syncCalls := 0
	store.lockDirectorySync = func(string) error {
		syncCalls++
		if syncCalls == 2 { return releaseErr }
		return nil
	}

	err = store.CompareAndSwapRetention(ctx, current.Generation, next, intent, retentionProofForTransitionTestV1(intent))
	if !errors.Is(err, persistErr) || !errors.Is(err, releaseErr) {
		t.Fatalf("retention CAS error = %v; want both persistence and lock-release errors", err)
	}
	if syncCalls != 2 {
		t.Fatalf("lock directory sync calls = %d; want acquisition and release", syncCalls)
	}
}

func TestWALManifestRetentionCASV1RejectsAnchorEvidenceNotInProof(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ResourceRecoveryTaskConsumerWALRetentionAnchorV1)
	}{
		{name: "prefix digest", mutate: func(anchor *ResourceRecoveryTaskConsumerWALRetentionAnchorV1) {
			anchor.WALPrefixHash[0] ^= 0xff
		}},
		{name: "WAL instance ID", mutate: func(anchor *ResourceRecoveryTaskConsumerWALRetentionAnchorV1) {
			anchor.WALInstanceID = strings.Repeat("a", 64)
		}},
		{name: "WAL path", mutate: func(anchor *ResourceRecoveryTaskConsumerWALRetentionAnchorV1) {
			anchor.WALPath = filepath.Join(t.TempDir(), "different.wal")
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			current, intent := retentionManifestForTransitionTestV1()
			if err := store.persist(current); err != nil {
				t.Fatal(err)
			}
			next := current
			next.Generation++
			next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
			proof := retentionProofForTransitionTestV1(intent)
			proof.WALInstanceID = strings.Repeat("b", 64)
			proof.WALPath = filepath.Join(dir, "source.wal")
			anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
				Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
				StreamID: intent.StreamID,
				WALInstanceID: proof.WALInstanceID,
				WALPath: proof.WALPath,
				ThroughSequence: intent.CheckpointThroughSequence,
				WALPrefixHash: proof.WALPrefixHash,
				CheckpointRevision: intent.CheckpointRevision,
				SnapshotRevision: intent.SnapshotRevision,
				ManifestGeneration: intent.TargetManifestGeneration,
				CreatedAt: intent.CreatedAt,
			}
			tt.mutate(&anchor)
			anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
			intent.Anchor = anchor
			intent.WALPrefixHash = anchor.WALPrefixHash
			if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
				t.Fatalf("mismatched but internally valid Anchor fixture rejected: %v", err)
			}
			fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer fence.release()
			if err := store.CompareAndSwapRetention(ctx, current.Generation, next, intent, proof); err == nil {
				t.Fatal("retention CAS accepted Anchor evidence that differs from the verified proof")
			}
			got, err := store.Load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !EqualWALManifestBytes(got, current) {
				t.Fatal("rejected mismatched Anchor changed the current manifest")
			}
		})
	}
}
