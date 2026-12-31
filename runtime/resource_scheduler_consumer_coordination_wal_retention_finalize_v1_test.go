package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeRetentionSegmentForFinalizeTestV1(t *testing.T, dir string, segment ResourceRecoveryTaskConsumerWALSegmentV1, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, segment.FileName), data, 0600); err != nil { t.Fatal(err) }
}

func TestWALRetentionFinalizeV1RemovesOnlyUnreferencedVerifiedPrefix(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	data1, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1, Payload:[]byte("one")})
	if err != nil { t.Fatal(err) }
	data2, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2, Payload:[]byte("two")})
	if err != nil { t.Fatal(err) }
	segments := []ResourceRecoveryTaskConsumerWALSegmentV1{
		{ID:"old-1",FileName:"old-1.wal",FirstSequence:1,LastSequence:1,FrameCount:1,ByteSize:uint64(len(data1)),SHA256:sha256.Sum256(data1),SealedAt:now},
		{ID:"old-2",FileName:"old-2.wal",FirstSequence:2,LastSequence:2,FrameCount:1,ByteSize:uint64(len(data2)),SHA256:sha256.Sum256(data2),SealedAt:now},
	}
	writeRetentionSegmentForFinalizeTestV1(t, dir, segments[0], data1)
	writeRetentionSegmentForFinalizeTestV1(t, dir, segments[1], data2)
	current := ResourceRecoveryTaskConsumerWALManifestV1{Version:resourceRecoveryTaskConsumerWALManifestVersionV1,Generation:4,Segments:segments,ActiveSegmentID:"active",ActiveFileName:"active.wal",ActiveFirstSequence:3}
	if err := store.persist(current); err != nil { t.Fatal(err) }
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version:resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,RetentionID:"ret-finalize",
		Phase:ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,StreamID:"stream",
		SourceManifestGeneration:4,TargetManifestGeneration:5,CheckpointThroughSequence:2,
		CheckpointRevision:8,SnapshotRevision:9,ProofHash:[32]byte{1},Segments:segments,CreatedAt:now,UpdatedAt:now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }
	next := current
	next.Generation = 5
	next.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{}
	if err := store.persist(next); err != nil { t.Fatal(err) }

	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err != nil { t.Fatal(err) }
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionCommittedV1 { t.Fatalf("phase=%q", got.Phase) }
	for _, segment := range segments {
		if _, err := os.Stat(filepath.Join(dir, segment.FileName)); !errors.Is(err, os.ErrNotExist) { t.Fatalf("segment %s still exists: %v", segment.ID, err) }
	}
	// Committed retries are idempotent.
	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err != nil { t.Fatalf("idempotent finalize: %v", err) }
}

func TestWALRetentionFinalizeV1RefusesReferencedOrCorruptFiles(t *testing.T) {
	ctx := context.Background()
	for _, corrupt := range []bool{false,true} {
		t.Run(map[bool]string{false:"still referenced",true:"digest mismatch"}[corrupt], func(t *testing.T) {
			dir := t.TempDir()
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"manifest.json"))
			if err != nil { t.Fatal(err) }
			now := time.Now().UTC()
			data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1,Payload:[]byte("data")})
			if err != nil { t.Fatal(err) }
			segment := ResourceRecoveryTaskConsumerWALSegmentV1{ID:"old",FileName:"old.wal",FirstSequence:1,LastSequence:1,FrameCount:1,ByteSize:uint64(len(data)),SHA256:sha256.Sum256(data),SealedAt:now}
			writeRetentionSegmentForFinalizeTestV1(t,dir,segment,data)
			intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{Version:resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,RetentionID:"ret-test",Phase:ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,StreamID:"stream",SourceManifestGeneration:1,TargetManifestGeneration:2,CheckpointThroughSequence:1,CheckpointRevision:2,SnapshotRevision:3,ProofHash:[32]byte{1},Segments:[]ResourceRecoveryTaskConsumerWALSegmentV1{segment},CreatedAt:now,UpdatedAt:now}
			if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }
			manifest := NewResourceRecoveryTaskConsumerWALManifestV1()
			manifest.Generation = 2
			if !corrupt { manifest.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{segment} }
			if err := store.persist(manifest); err != nil { t.Fatal(err) }
			if corrupt {
				if err := os.WriteFile(filepath.Join(dir,segment.FileName),[]byte("tampered"),0600); err != nil { t.Fatal(err) }
			}
			if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx,dir,store); err == nil { t.Fatal("unsafe finalization succeeded") }
			if _, err := os.Stat(filepath.Join(dir,segment.FileName)); err != nil { t.Fatalf("unsafe finalization removed or lost source file: %v",err) }
		})
	}
}

func TestWALRetentionFinalizeV1ReleasesLocksOnceWhenReaderIsActive(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	lease, err := acquireFileResourceRecoveryTaskConsumerWALReaderLeaseWithSyncV1(dir, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	lockOps.syncDirectory = func(string) error { return nil }
	err = finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
		ctx, dir, store, os.Rename, os.Remove, func(string) error { return nil }, nil, os.Lstat, lockOps,
	)
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALActiveReadersV1) {
		t.Fatalf("finalizer with active reader returned %v", err)
	}
	if strings.Contains(err.Error(), "release WAL") {
		t.Fatalf("finalizer attempted duplicate lock release: %v", err)
	}
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}
	gateLock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(
		filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderGateV1), lockOps,
	)
	if err != nil {
		t.Fatalf("reader gate remained held after refusal: %v", err)
	}
	if err := gateLock.release(); err != nil {
		t.Fatalf("release reacquired reader gate: %v", err)
	}
}

func TestWALRetentionFinalizeV1RecoversAfterUnlinkBeforeFilesRemovedPhase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("already removed")})
	if err != nil { t.Fatal(err) }
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "crash-prefix", FileName: "crash-prefix.wal", FirstSequence: 1, LastSequence: 1,
		FrameCount: 1, ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
	}
	// Simulate a crash after unlink completed but before the phase transition
	// to FilesRemoved was durably recorded.
	manifest := NewResourceRecoveryTaskConsumerWALManifestV1()
	manifest.Generation = 12
	manifest.ActiveSegmentID = "active"
	manifest.ActiveFileName = "active.wal"
	manifest.ActiveFirstSequence = 2
	// This fixture represents a crash state whose Manifest is already
	// durable. Write the snapshot directly: this test targets recovery after
	// unlink, not the Manifest writer's platform-specific directory fsync.
	manifestData, err := json.Marshal(manifest)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manifestData, 0600); err != nil { t.Fatal(err) }
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-crash-unlink", Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "stream", SourceManifestGeneration: 11, TargetManifestGeneration: 12,
		CheckpointThroughSequence: 1, CheckpointRevision: 4, SnapshotRevision: 5,
		ProofHash: [32]byte{9}, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }
	// The segment is intentionally absent: unlink happened before the crash.
	lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	lockOps.syncDirectory = func(string) error { return nil }
	if err := finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
		ctx, dir, store, os.Rename, os.Remove, func(string) error { return nil },
		nil, os.Lstat, lockOps,
	); err != nil {
		t.Fatalf("finalizer did not recover missing already-unlinked segment: %v", err)
	}
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionCommittedV1 {
		t.Fatalf("recovered phase=%q, want committed", got.Phase)
	}
	if _, err := os.Stat(filepath.Join(dir, segment.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("already-unlinked segment unexpectedly exists: %v", err)
	}
}


func TestWALRetentionFinalizeV1RejectsTargetManifestDigestMismatch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 1, Payload: []byte("must remain on digest mismatch"),
	})
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "digest-guard", FileName: "digest-guard.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
	}
	writeRetentionSegmentForFinalizeTestV1(t, dir, segment, data)

	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: 2, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{},
		ActiveSegmentID: "active", ActiveFileName: "active.wal", ActiveFirstSequence: 2,
	}
	if err := store.persist(manifest); err != nil {
		t.Fatal(err)
	}
	actualDigest, err := WALManifestDigestV1(manifest)
	if err != nil {
		t.Fatal(err)
	}
	wrongDigest := actualDigest
	wrongDigest[0] ^= 0xff
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-digest-mismatch",
		Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		SourceManifestHash: [32]byte{1}, TargetManifestHash: wrongDigest,
		CheckpointThroughSequence: 1, CheckpointRevision: 2, SnapshotRevision: 3,
		ProofHash: [32]byte{4}, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil {
		t.Fatal(err)
	}

	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err == nil {
		t.Fatal("finalizer accepted same-generation Manifest with mismatched digest")
	}
	if _, err := os.Stat(filepath.Join(dir, segment.FileName)); err != nil {
		t.Fatalf("finalizer removed source segment after digest mismatch: %v", err)
	}
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 {
		t.Fatalf("intent phase changed after rejected finalization: %q", got.Phase)
	}
}


func TestWALRetentionFinalizeV1PersistsIntentAnchorBeforeUnlink(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 1, Payload: []byte("anchored prefix"),
	})
	if err != nil { t.Fatal(err) }
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "anchored-prefix", FileName: "anchored-prefix.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
	}
	writeRetentionSegmentForFinalizeTestV1(t, dir, segment, data)
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: 2, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{},
		ActiveSegmentID: "active", ActiveFileName: "active.wal", ActiveFirstSequence: 2,
	}
	if err := store.persist(manifest); err != nil { t.Fatal(err) }
	targetHash, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "stream", ThroughSequence: 1, WALPrefixHash: [32]byte{7},
		CheckpointRevision: 2, SnapshotRevision: 3, ManifestGeneration: 2,
		CreatedAt: now,
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-anchor", Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		SourceManifestHash: [32]byte{1}, TargetManifestHash: targetHash,
		CheckpointThroughSequence: 1, CheckpointRevision: 2, SnapshotRevision: 3,
		ProofHash: [32]byte{4}, Anchor: anchor,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }
	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err != nil {
		t.Fatalf("finalize anchored retention: %v", err)
	}
	gotAnchor, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil { t.Fatalf("load persisted anchor: %v", err) }
	if gotAnchor != anchor { t.Fatalf("persisted anchor differs from immutable intent: got %+v want %+v", gotAnchor, anchor) }
	if _, err := os.Stat(filepath.Join(dir, segment.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("anchored prefix was not removed after anchor publication: %v", err)
	}
}


func TestWALRetentionFinalizeV1RestartsAfterAnchorDurableBeforeUnlink(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 1, Payload: []byte("durable prefix before unlink"),
	})
	if err != nil { t.Fatal(err) }
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "restart-anchor-prefix", FileName: "restart-anchor-prefix.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
	}
	// A corrupt on-disk copy makes finalization stop after publishing the
	// Anchor but before unlink. The immutable intent retains the expected bytes.
	if err := os.WriteFile(filepath.Join(dir, segment.FileName), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: 2, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{},
		ActiveSegmentID: "active-after-restart", ActiveFileName: "active-after-restart.wal",
		ActiveFirstSequence: 2,
	}
	if err := store.persist(manifest); err != nil { t.Fatal(err) }
	targetHash, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	proof := ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: "stream", ThroughSequence: 1, VerifiedFrames: 1,
		WALPrefixHash: [32]byte{0x31}, CheckpointRevision: 4,
		SnapshotRevision: 5, ProofHash: [32]byte{0x32},
	}
	anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, 2, nil, now)
	if err != nil { t.Fatal(err) }
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-restart-anchor-before-unlink",
		Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		SourceManifestHash: [32]byte{0x21}, TargetManifestHash: targetHash,
		CheckpointThroughSequence: 1, CheckpointRevision: 4, SnapshotRevision: 5,
		ProofHash: proof.ProofHash, Anchor: anchor,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil {
		t.Fatal(err)
	}

	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err == nil {
		t.Fatal("finalizer removed a segment whose bytes did not match immutable intent")
	}
	persistedAnchor, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil { t.Fatalf("Anchor must be durable before attempted unlink: %v", err) }
	if persistedAnchor != anchor { t.Fatalf("persisted Anchor mismatch: got %+v want %+v", persistedAnchor, anchor) }
	if _, err := os.Stat(filepath.Join(dir, segment.FileName)); err != nil {
		t.Fatalf("failed finalization removed or lost segment: %v", err)
	}
	persistedIntent, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if persistedIntent.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 {
		t.Fatalf("intent advanced despite pre-unlink failure: %q", persistedIntent.Phase)
	}

	// Model process restart: discard the first store handle and reopen all
	// durable state from the same directory before retrying finalization.
	store, err = OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, segment.FileName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err != nil {
		t.Fatalf("restart retry did not finish the same retention transaction: %v", err)
	}
	persistedIntent, err = LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if persistedIntent.Phase != ResourceRecoveryTaskConsumerWALRetentionCommittedV1 {
		t.Fatalf("restart retry phase=%q, want committed", persistedIntent.Phase)
	}
	if got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir); err != nil || got != anchor {
		t.Fatalf("restart changed durable Anchor: got=%+v err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, segment.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("verified prefix still exists after successful retry: %v", err)
	}
}


func TestWALRetentionFinalizeV1RestartsAfterPartialSegmentUnlink(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	frames := [][]byte{
		mustEncodeRetentionFrameForFinalizeTestV1(t, 1, "first authorized segment"),
		mustEncodeRetentionFrameForFinalizeTestV1(t, 2, "second authorized segment"),
	}
	segments := make([]ResourceRecoveryTaskConsumerWALSegmentV1, 2)
	for i, data := range frames {
		segments[i] = ResourceRecoveryTaskConsumerWALSegmentV1{
			ID: []string{"partial-first", "partial-second"}[i],
			FileName: []string{"partial-first.wal", "partial-second.wal"}[i],
			FirstSequence: uint64(i+1), LastSequence: uint64(i+1), FrameCount: 1,
			ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
		}
	}
	writeRetentionSegmentForFinalizeTestV1(t, dir, segments[0], frames[0])
	// The second segment is deliberately corrupt. Finalization must remove
	// the first verified segment, stop at the second, and remain restartable.
	writeRetentionSegmentForFinalizeTestV1(t, dir, segments[1], []byte("corrupt second segment"))
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1, Generation: 2,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{},
		ActiveSegmentID: "partial-active", ActiveFileName: "partial-active.wal",
		ActiveFirstSequence: 3,
	}
	if err := store.persist(manifest); err != nil { t.Fatal(err) }
	targetHash, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	proof := ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: "partial-stream", ThroughSequence: 2, VerifiedFrames: 2,
		WALPrefixHash: [32]byte{0x41}, CheckpointRevision: 6,
		SnapshotRevision: 7, ProofHash: [32]byte{0x42},
	}
	anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, 2, nil, now)
	if err != nil { t.Fatal(err) }
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-restart-partial-unlink",
		Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "partial-stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		SourceManifestHash: [32]byte{0x51}, TargetManifestHash: targetHash,
		CheckpointThroughSequence: 2, CheckpointRevision: 6, SnapshotRevision: 7,
		ProofHash: proof.ProofHash, Anchor: anchor, Segments: segments,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }

	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err == nil {
		t.Fatal("finalizer succeeded despite corrupt second segment")
	}
	if _, err := os.Stat(filepath.Join(dir, segments[0].FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("first verified segment was not removed before injected failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, segments[1].FileName)); err != nil {
		t.Fatalf("second segment disappeared despite failed verification: %v", err)
	}
	gotAnchor, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil || gotAnchor != anchor {
		t.Fatalf("Anchor was not durable across partial unlink: got=%+v err=%v", gotAnchor, err)
	}
	gotIntent, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if gotIntent.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 {
		t.Fatalf("intent advanced after partial unlink failure: %q", gotIntent.Phase)
	}

	// Simulate a process restart, restore the second authorized segment, and
	// retry. The already-missing first segment must be accepted idempotently.
	store, err = OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	writeRetentionSegmentForFinalizeTestV1(t, dir, segments[1], frames[1])
	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err != nil {
		t.Fatalf("restart retry after partial unlink failed: %v", err)
	}
	gotIntent, err = LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if gotIntent.Phase != ResourceRecoveryTaskConsumerWALRetentionCommittedV1 {
		t.Fatalf("restart retry phase=%q, want committed", gotIntent.Phase)
	}
	for _, segment := range segments {
		if _, err := os.Stat(filepath.Join(dir, segment.FileName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("authorized segment %q remains after successful retry: %v", segment.ID, err)
		}
	}
}

func mustEncodeRetentionFrameForFinalizeTestV1(t *testing.T, sequence uint64, payload string) []byte {
	t.Helper()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: sequence, Payload: []byte(payload),
	})
	if err != nil { t.Fatal(err) }
	return data
}


func TestWALRetentionFinalizeV1RecoversInjectedUnlinkAndDirectorySyncFailures(t *testing.T) {
	for _, failurePoint := range []string{"second unlink", "directory sync", "quarantine directory cleanup", "directory retirement operation"} {
		t.Run(failurePoint, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			manifestPath := filepath.Join(dir, "manifest.json")
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
			if err != nil { t.Fatal(err) }
			now := time.Now().UTC()
			segments := make([]ResourceRecoveryTaskConsumerWALSegmentV1, 2)
			for i, payload := range []string{"first", "second"} {
				data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
					Sequence: uint64(i+1), Payload: []byte(payload),
				})
				if err != nil { t.Fatal(err) }
				segments[i] = ResourceRecoveryTaskConsumerWALSegmentV1{
					ID: []string{"fault-first", "fault-second"}[i],
					FileName: []string{"fault-first.wal", "fault-second.wal"}[i],
					FirstSequence: uint64(i+1), LastSequence: uint64(i+1), FrameCount: 1,
					ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
				}
				writeRetentionSegmentForFinalizeTestV1(t, dir, segments[i], data)
			}
			manifest := ResourceRecoveryTaskConsumerWALManifestV1{
				Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
				Generation: 2, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{},
				ActiveSegmentID: "fault-active", ActiveFileName: "fault-active.wal",
				ActiveFirstSequence: 3,
			}
			if err := store.persist(manifest); err != nil { t.Fatal(err) }
			targetHash, err := WALManifestDigestV1(manifest)
			if err != nil { t.Fatal(err) }
			intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
				Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
				RetentionID: "ret-injected-"+strings.ReplaceAll(failurePoint, " ", "-"),
				Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
				StreamID: "injected-failure-stream",
				SourceManifestGeneration: 1, TargetManifestGeneration: 2,
				SourceManifestHash: [32]byte{0x70}, TargetManifestHash: targetHash,
				CheckpointThroughSequence: 2, CheckpointRevision: 4, SnapshotRevision: 5,
				ProofHash: [32]byte{0x71}, Segments: segments,
				CreatedAt: now, UpdatedAt: now,
			}
			if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }

			removeCalls := 0
			cleanupInjected := false
			remove := func(path string) error {
				if strings.HasSuffix(path, ".wal") {
					removeCalls++
					if failurePoint == "second unlink" && removeCalls == 2 {
						return errors.New("injected unlink failure")
					}
				}
				if failurePoint == "quarantine directory cleanup" &&
					strings.HasPrefix(filepath.Base(path), ".wal-retention-quarantine-") &&
					!cleanupInjected {
					cleanupInjected = true
					return errors.New("injected quarantine directory cleanup failure")
				}
				return os.Remove(path)
			}
			syncCalls := 0
			syncDir := func(path string) error {
				syncCalls++
				if failurePoint == "directory sync" {
					return errors.New("injected directory sync failure")
				}
				// This test exercises retry state transitions, not platform
				// directory-fsync behavior. Dedicated durability tests cover
				// the real filesystem sync implementation.
				return nil
			}
			var retirementOps []func(string, os.FileInfo, func(string) error) error
			if failurePoint == "directory retirement operation" {
				retirementOps = append(retirementOps, func(path string, expected os.FileInfo, syncDirectory func(string) error) error {
					cleanupInjected = true
					if !strings.HasPrefix(filepath.Base(path), ".wal-retention-quarantine-") || expected == nil || !expected.IsDir() {
						t.Fatalf("unexpected directory retirement target path=%q expected=%v", path, expected)
					}
					return errors.New("injected directory retirement operation failure")
				})
			}
			if err := finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsV1(
				ctx, dir, store, os.Rename, remove, syncDir, retirementOps...,
			); err == nil {
				t.Fatal("injected finalization failure was ignored")
			}

			firstPath := filepath.Join(dir, segments[0].FileName)
			secondPath := filepath.Join(dir, segments[1].FileName)
			if _, err := os.Stat(firstPath); failurePoint == "second unlink" && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("first segment should be removed before injected second unlink failure: %v", err)
			}
			if _, err := os.Stat(secondPath); failurePoint == "second unlink" && err != nil {
				t.Fatalf("second segment must remain after failed unlink: %v", err)
			}
			if failurePoint == "directory sync" {
				if syncCalls != 1 || removeCalls != 0 {
					t.Fatalf("sync failure must stop before unlink: syncCalls=%d removeCalls=%d", syncCalls, removeCalls)
				}
				if _, err := os.Stat(firstPath); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("first segment should be moved into quarantine before sync failure: %v", err)
				}
				if _, err := os.Stat(secondPath); err != nil {
					t.Fatalf("second segment must remain untouched after first quarantine sync failure: %v", err)
				}
				matches, err := filepath.Glob(filepath.Join(dir, ".wal-retention-quarantine-*", segments[0].FileName))
				if err != nil || len(matches) != 1 {
					t.Fatalf("first segment must remain recoverable in quarantine: matches=%v err=%v", matches, err)
				}
			}
			if failurePoint == "quarantine directory cleanup" || failurePoint == "directory retirement operation" {
				if !cleanupInjected || (failurePoint == "quarantine directory cleanup" && removeCalls != 1) || (failurePoint == "directory retirement operation" && removeCalls != 1) {
					t.Fatalf("cleanup fault was not reached after exactly one segment unlink: injected=%v removeCalls=%d", cleanupInjected, removeCalls)
				}
				if _, err := os.Stat(firstPath); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("first segment should be unlinked before quarantine cleanup failure: %v", err)
				}
				if _, err := os.Stat(secondPath); err != nil {
					t.Fatalf("second segment must remain after quarantine cleanup failure: %v", err)
				}
				matches, err := filepath.Glob(filepath.Join(dir, ".wal-retention-quarantine-*"))
				if err != nil || len(matches) != 1 {
					t.Fatalf("empty quarantine directory should remain retryable: matches=%v err=%v", matches, err)
				}
				entries, err := os.ReadDir(matches[0])
				if err != nil || len(entries) != 0 {
					t.Fatalf("quarantine directory should be empty after unlink: entries=%v err=%v", entries, err)
				}
			}
			persisted, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
			if err != nil { t.Fatal(err) }
			if persisted.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 {
				t.Fatalf("intent phase advanced despite injected durability failure: %q", persisted.Phase)
			}

			// Reopen after the failed operation. A retry must accept already
			// missing files, finish any remaining unlink, sync the directory,
			// and commit the exact same immutable transaction.
			store, err = OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
			if err != nil { t.Fatal(err) }
			if err := finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsV1(
				ctx, dir, store, os.Rename, os.Remove, func(string) error { return nil },
			); err != nil {
				t.Fatalf("restart retry failed: %v", err)
			}
			persisted, err = LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
			if err != nil { t.Fatal(err) }
			if persisted.Phase != ResourceRecoveryTaskConsumerWALRetentionCommittedV1 {
				t.Fatalf("restart retry phase=%q, want committed", persisted.Phase)
			}
			for _, segment := range segments {
				if _, err := os.Stat(filepath.Join(dir, segment.FileName)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("segment %q remains after restart retry: %v", segment.ID, err)
				}
			}
		})
	}
}


func TestWALRetentionFinalizeV1QuarantinePreservesReplacementInode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir,"segment.wal")
	replacementPath := filepath.Join(dir,"replacement.wal")
	original := []byte("original verified segment")
	replacement := []byte("replacement must never be deleted")
	if err := os.WriteFile(path,original,0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(replacementPath,replacement,0600); err != nil { t.Fatal(err) }
	expected,err := os.Lstat(path); if err != nil { t.Fatal(err) }
	rename := func(oldPath,newPath string) error {
		if err := os.Remove(oldPath); err != nil { return err }
		if err := os.Rename(replacementPath,oldPath); err != nil { return err }
		return os.Rename(oldPath,newPath)
	}
	removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
		path,
		ResourceRecoveryTaskConsumerWALSegmentV1{ID: "replacement", FileName: "segment.wal", ByteSize: uint64(len(original)), SHA256: sha256.Sum256(original)},
		expected, rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || !strings.Contains(err.Error(),"unexpected inode preserved") {
		t.Fatalf("quarantine result removed=%v err=%v, want replacement preservation",removed,err)
	}
	matches,err := filepath.Glob(filepath.Join(dir,".wal-retention-quarantine-*","segment.wal"))
	if err != nil || len(matches)!=1 { t.Fatalf("quarantined replacement not found: paths=%v err=%v",matches,err) }
	got,err := os.ReadFile(matches[0])
	if err != nil || !bytes.Equal(got,replacement) { t.Fatalf("replacement data lost: data=%q err=%v",got,err) }
	if _,err := os.Stat(path); !errors.Is(err,os.ErrNotExist) { t.Fatalf("replacement unexpectedly remains at original path: %v",err) }
}


// saveWALRetentionFinalizeTestIntentV1 persists a fixture through every
// durable phase instead of bypassing the production transition validator.
func saveWALRetentionFinalizeTestIntentV1(
	t *testing.T,
	ctx context.Context,
	directory string,
	intent ResourceRecoveryTaskConsumerWALRetentionIntentV1,
) error {
	t.Helper()
	if ctx == nil {
		return fmt.Errorf("nil WAL retention fixture context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if walRetentionPhaseRankV1(intent.Phase) == 0 {
		return fmt.Errorf("unsupported retention fixture target phase %q", intent.Phase)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
		return fmt.Errorf("invalid retention fixture intent: %w", err)
	}
	// The finalization tests begin from a chosen durable logical phase; they
	// do not test the intent writer's phase-by-phase publication protocol.
	// Persist that snapshot once instead of rewriting Prepared, ManifestPublished,
	// FilesRemoved, and Committed in sequence for every fixture.
	intentData, err := json.Marshal(intent)
	if err != nil {
		return fmt.Errorf("encode retention fixture intent: %w", err)
	}
	if err := os.WriteFile(filepath.Join(directory, ".wal-retention.intent.json"), intentData, 0600); err != nil {
		return fmt.Errorf("persist retention fixture phase %q: %w", intent.Phase, err)
	}
	return nil
}

func TestWALRetentionFinalizeV1RecoversSegmentStrandedInQuarantine(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("stranded in quarantine")})
	if err != nil { t.Fatal(err) }
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "stranded", FileName: "stranded.wal", FirstSequence: 1, LastSequence: 1,
		FrameCount: 1, ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
	}
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1, Generation: 2,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{},
		ActiveSegmentID: "active", ActiveFileName: "active.wal", ActiveFirstSequence: 2,
	}
	if err := store.persist(manifest); err != nil { t.Fatal(err) }
	targetHash, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-stranded-quarantine",
		Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		SourceManifestHash: [32]byte{1}, TargetManifestHash: targetHash,
		CheckpointThroughSequence: 1, CheckpointRevision: 2, SnapshotRevision: 3,
		ProofHash: [32]byte{4}, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }

	// Simulate process death after rename into quarantine but before unlink.
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-crash")
	if err := os.Mkdir(quarantineDir, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(quarantineDir, segment.FileName), data, 0600); err != nil { t.Fatal(err) }

	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err != nil {
		t.Fatalf("finalizer did not recover stranded quarantine entry: %v", err)
	}
	if _, err := os.Stat(filepath.Join(quarantineDir, segment.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("verified stranded segment remained in quarantine: %v", err)
	}
	if _, err := os.Stat(quarantineDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty crash quarantine was not retired: %v", err)
	}
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionCommittedV1 {
		t.Fatalf("intent phase=%q, want committed", got.Phase)
	}
}

func TestWALRetentionFinalizeV1PreservesMismatchedQuarantinedSegment(t *testing.T) {
	dir := t.TempDir()
	original := []byte("expected segment")
	now := time.Now().UTC()
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "quarantine-mismatch", FileName: "quarantine-mismatch.wal",
		ByteSize: uint64(len(original)), SHA256: sha256.Sum256(original), SealedAt: now,
	}
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-mismatch")
	if err := os.Mkdir(quarantineDir, 0700); err != nil { t.Fatal(err) }
	replacement := []byte("replacement segment")
	path := filepath.Join(quarantineDir, segment.FileName)
	if err := os.WriteFile(path, replacement, 0600); err != nil { t.Fatal(err) }
	if _, err := recoverQuarantinedWALRetentionSegmentV1(dir, segment, os.Rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1); err == nil {
		t.Fatal("recovery accepted a quarantined segment with mismatched immutable digest")
	}
	got, err := os.ReadFile(path)
	if err != nil { t.Fatalf("mismatched quarantined file was not preserved: %v", err) }
	if !bytes.Equal(got, replacement) { t.Fatalf("quarantined replacement changed: %q", got) }
}


func TestWALRetentionFinalizeV1RechecksDigestAfterQuarantineMove(t *testing.T) {
	dir := t.TempDir()
	original := []byte("verified before move")
	replacement := []byte("mutated same inode after move")
	now := time.Now().UTC()
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "mutated-after-move", FileName: "mutated-after-move.wal",
		ByteSize: uint64(len(original)), SHA256: sha256.Sum256(original), SealedAt: now,
	}
	path := filepath.Join(dir, segment.FileName)
	if err := os.WriteFile(path, original, 0600); err != nil { t.Fatal(err) }
	info, err := os.Lstat(path)
	if err != nil { t.Fatal(err) }
	renameAndMutate := func(oldPath, newPath string) error {
		if err := os.Rename(oldPath, newPath); err != nil { return err }
		return os.WriteFile(newPath, replacement, 0600) // truncate/write the same moved inode.
	}
	if _, err := quarantineAndRemoveVerifiedWALSegmentV1(path, segment, info, renameAndMutate, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1); err == nil {
		t.Fatal("quarantine removal accepted bytes mutated in-place after the pre-move verification")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("moved segment unexpectedly returned to source path: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil { t.Fatal(err) }
	preserved := false
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), ".wal-retention-quarantine-") { continue }
		got, readErr := os.ReadFile(filepath.Join(dir, entry.Name(), segment.FileName))
		if readErr == nil && bytes.Equal(got, replacement) { preserved = true }
	}
	if !preserved { t.Fatal("mutated quarantined inode was not preserved for recovery") }
}


func TestWALRetentionFinalizeV1CommittedRetryResyncsIntentDirectory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// The Committed retry path validates the store's directory identity but
	// does not read or mutate the Manifest. Construct the minimal store handle
	// directly so this test isolates intent-directory resynchronization rather
	// than paying for unrelated Manifest initialization and lock/fsync work.
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{
		path: filepath.Join(dir, "manifest.json"),
	}
	now := time.Now().UTC()
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "committed-retry", FileName: "committed-retry.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1, ByteSize: 1,
		SHA256: sha256.Sum256([]byte("x")), SealedAt: now,
	}
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-committed-resync", Phase: ResourceRecoveryTaskConsumerWALRetentionCommittedV1,
		StreamID: "stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		CheckpointThroughSequence: 1, CheckpointRevision: 2, SnapshotRevision: 3,
		ProofHash: [32]byte{1}, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }

	// This regression targets the committed intent's directory-resync retry.
	// Keep lock durability and lifecycle-gate plumbing deterministic so the
	// test does not depend on platform-specific directory handles.
	lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	lockOps.syncDirectory = func(string) error { return nil }
	lockOps.acquireGate = func(string) (func() error, error) {
		return func() error { return nil }, nil
	}

	syncCalls := 0
	failSync := func(path string) error {
		syncCalls++
		if path != dir { t.Fatalf("sync path=%q, want WAL directory %q", path, dir) }
		return errors.New("injected committed intent directory sync failure")
	}
	if err := finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(ctx, dir, store, os.Rename, os.Remove, failSync, nil, os.Lstat, lockOps); err == nil {
		t.Fatal("Committed retry accepted without a successful directory sync")
	}
	if syncCalls != 1 { t.Fatalf("sync calls=%d, want 1", syncCalls) }

	syncCalls = 0
	if err := finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(ctx, dir, store, os.Rename, os.Remove, func(path string) error {
		syncCalls++
		if path != dir { t.Fatalf("retry sync path=%q, want %q", path, dir) }
		return nil
	}, nil, os.Lstat, lockOps); err != nil {
		t.Fatalf("Committed retry did not recover after directory sync failure: %v", err)
	}
	if syncCalls != 1 { t.Fatalf("successful retry sync calls=%d, want 1", syncCalls) }
}

	
func TestWALRetentionFinalizeV1CommittedRetryRequiresMatchingAnchor(t *testing.T) {
	for _, mode := range []string{"missing", "corrupt", "replaced", "later-unlinked", "later-missing-predecessor"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
			if err != nil { t.Fatal(err) }
			now := time.Now().UTC()
			proof := retentionProofForAnchorTestV1()
			proof.ThroughSequence = 1
			proof.CheckpointRevision = 2
			proof.SnapshotRevision = 3
			anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, 2, nil, now)
			if err != nil { t.Fatal(err) }
			intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
				Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
				RetentionID: "ret-committed-anchor-" + mode,
				Phase: ResourceRecoveryTaskConsumerWALRetentionCommittedV1,
				StreamID: proof.StreamID, SourceManifestGeneration: 1, TargetManifestGeneration: 2,
				CheckpointThroughSequence: proof.ThroughSequence,
				CheckpointRevision: proof.CheckpointRevision, SnapshotRevision: proof.SnapshotRevision,
				ProofHash: proof.ProofHash, WALPrefixHash: proof.WALPrefixHash, Anchor: anchor,
				Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{{
					ID: "committed-anchor", FileName: "committed-anchor.wal",
					FirstSequence: 1, LastSequence: 1, FrameCount: 1, ByteSize: 1,
					SHA256: sha256.Sum256([]byte("x")), SealedAt: now,
				}},
				CreatedAt: now, UpdatedAt: now,
			}
			// This test exercises committed-retry validation, not the anchor
			// writer's atomic-publication contract (covered by anchor tests).
			// Write the already-validated fixture directly so five subtests do
			// not each pay for an unrelated temp-file and directory-sync cycle.
			anchorData, err := json.Marshal(anchor)
			if err != nil { t.Fatal(err) }
			anchorPath := filepath.Join(dir, ".wal-retention.anchor.json")
			if err := os.WriteFile(anchorPath, anchorData, 0600); err != nil { t.Fatal(err) }
			if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }
			switch mode {
			case "missing":
				if err := os.Remove(anchorPath); err != nil { t.Fatal(err) }
			case "corrupt":
				if err := os.WriteFile(anchorPath, []byte("{"), 0600); err != nil { t.Fatal(err) }
			case "replaced":
				replacement := anchor
				replacement.WALPrefixHash = [32]byte{99}
				replacement.AnchorHash = canonicalWALRetentionAnchorHashV1(replacement)
				data, err := json.Marshal(replacement)
				if err != nil { t.Fatal(err) }
				if err := os.WriteFile(anchorPath, data, 0600); err != nil { t.Fatal(err) }
			case "later-unlinked", "later-missing-predecessor":
				replacement := anchor
				replacement.ManifestGeneration = anchor.ManifestGeneration + 1
				replacement.ThroughSequence = anchor.ThroughSequence + 1
				replacement.CreatedAt = anchor.CreatedAt.Add(time.Second)
				if mode == "later-unlinked" {
					replacement.PreviousAnchorHash = [32]byte{0x7f}
				} else {
					replacement.ManifestGeneration++
					replacement.PreviousAnchorHash = [32]byte{}
				}
				replacement.AnchorHash = canonicalWALRetentionAnchorHashV1(replacement)
				if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(replacement); err != nil {
					t.Fatalf("replacement fixture is not individually valid: %v", err)
				}
				data, err := json.Marshal(replacement)
				if err != nil { t.Fatal(err) }
				if err := os.WriteFile(anchorPath, data, 0600); err != nil { t.Fatal(err) }
			}
			// This test targets committed-anchor identity validation, not
			// platform directory-fsync latency. Keep real lock files and
			// ownership checks, but isolate the directory durability hook.
			lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
			lockOps.syncDirectory = func(string) error { return nil }
			if err := finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
				ctx, dir, store, os.Rename, os.Remove,
				func(string) error { return nil }, nil, os.Lstat, lockOps,
			); err == nil {
				t.Fatalf("Committed retry accepted %s on-disk anchor", mode)
			}
		})
	}
}


func TestWALRetentionQuarantineRollbackSyncsBothDirectoriesV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "segment.wal")
	data := []byte("verified segment retained after unlink failure")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID:       "rollback",
		FileName: filepath.Base(path),
		ByteSize: uint64(len(data)),
		SHA256:   sha256.Sum256(data),
	}
	expected, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	injectedUnlinkErr := errors.New("injected unlink failure")
	var quarantineDir string
	var walSyncCalls, quarantineSyncCalls int
	syncDirectory := func(syncPath string) error {
		if filepath.Clean(syncPath) == filepath.Clean(dir) {
			walSyncCalls++
		} else {
			quarantineDir = syncPath
			quarantineSyncCalls++
		}
		return syncResourceRecoveryTaskConsumerWALDirectoryV1(syncPath)
	}
	removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
		path, segment, expected, func(oldPath, newPath string) error {
			return renameWALTestFileAndRequireStableIdentityV1(t, oldPath, newPath, expected)
		},
		func(string) error { return injectedUnlinkErr },
		syncDirectory,
	)
	if err != nil && strings.Contains(err.Error(), "segment changed identity during quarantine") {
		t.Skipf("filesystem does not provide stable os.SameFile identity across post-rename stats: %v", err)
	}
	if removed || !errors.Is(err, injectedUnlinkErr) {
		t.Fatalf("rollback result removed=%v err=%v, want injected unlink failure", removed, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("verified segment was not restored: data=%q err=%v", got, err)
	}
	if walSyncCalls != 3 || quarantineSyncCalls != 2 {
		t.Fatalf("rollback directory syncs WAL=%d quarantine=%d, want 3 and 2 (quarantine=%q)", walSyncCalls, quarantineSyncCalls, quarantineDir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("rollback left unexpected quarantine artifacts: %v", entries)
	}
}


func TestWALRetentionQuarantineRollbackReportsDirectorySyncFailuresV1(t *testing.T) {
	for _, failureCall := range []int{3, 4} {
		t.Run(fmt.Sprintf("sync call %d", failureCall), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "segment.wal")
			data := []byte("verified segment retained after rollback sync failure")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			segment := ResourceRecoveryTaskConsumerWALSegmentV1{
				ID: "rollback-sync", FileName: filepath.Base(path),
				ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data),
			}
			expected, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			unlinkErr := errors.New("injected unlink failure")
			syncErr := errors.New("injected rollback directory sync failure")
			syncCalls := 0
			removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
				path, segment, expected, func(oldPath, newPath string) error {
					return renameWALTestFileAndRequireStableIdentityV1(t, oldPath, newPath, expected)
				},
				func(string) error { return unlinkErr },
				func(syncPath string) error {
					syncCalls++
					if syncCalls == failureCall {
						return syncErr
					}
					return syncResourceRecoveryTaskConsumerWALDirectoryV1(syncPath)
				},
			)
			// On some Windows-compatible filesystems, the first SameFile
			// check immediately after Rename succeeds but a subsequent Lstat
			// reports an unstable file identity. The production path must fail
			// closed in that case; this fixture cannot safely assert the later
			// rollback/unlink behavior on such a filesystem.
			if err != nil && strings.Contains(err.Error(), "segment changed identity during quarantine") {
				t.Skipf("filesystem does not provide stable os.SameFile identity across post-rename stats: %v", err)
			}
			if removed || !errors.Is(err, unlinkErr) || !errors.Is(err, syncErr) {
				t.Fatalf("rollback result removed=%v err=%v, want both unlink and sync failures", removed, err)
			}
			if syncCalls != failureCall {
				t.Fatalf("directory sync calls=%d, want failure at call %d", syncCalls, failureCall)
			}
			got, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(got, data) {
				t.Fatalf("verified segment was not restored: data=%q err=%v", got, readErr)
			}
			entries, readErr := os.ReadDir(dir)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(entries) != 2 || entries[0].Name() != filepath.Base(path) && entries[1].Name() != filepath.Base(path) {
				t.Fatalf("rollback did not retain only the restored segment and recoverable quarantine directory: %v", entries)
			}
			for _, entry := range entries {
				if entry.IsDir() && strings.HasPrefix(entry.Name(), ".wal-retention-quarantine-") {
					quarantined, err := os.ReadDir(filepath.Join(dir, entry.Name()))
					if err != nil || len(quarantined) != 0 {
						t.Fatalf("failed rollback left unexpected quarantine contents: entries=%v err=%v", quarantined, err)
					}
				}
			}
		})
	}
}


func TestWALRetentionQuarantineSetupReportsCleanupFailureV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "segment.wal")
	data := []byte("segment whose quarantine rename fails")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	renameErr := errors.New("injected quarantine rename failure")
	cleanupErr := errors.New("injected quarantine directory cleanup failure")
	removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
		path,
		ResourceRecoveryTaskConsumerWALSegmentV1{
			ID: "setup-cleanup", FileName: filepath.Base(path),
			ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data),
		},
		info,
		func(string, string) error { return renameErr },
		func(removePath string) error {
			if removePath != path && strings.HasPrefix(filepath.Base(removePath), ".wal-retention-quarantine-") {
				return cleanupErr
			}
			return os.Remove(removePath)
		},
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if removed || !errors.Is(err, renameErr) || !errors.Is(err, cleanupErr) {
		t.Fatalf("setup result removed=%v err=%v, want both rename and cleanup failures", removed, err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(got, data) {
		t.Fatalf("source segment changed after failed quarantine setup: data=%q err=%v", got, readErr)
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 2 {
		t.Fatalf("failed cleanup should leave source plus recoverable empty quarantine directory, got %v", entries)
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), ".wal-retention-quarantine-") {
			quarantined, err := os.ReadDir(filepath.Join(dir, entry.Name()))
			if err != nil || len(quarantined) != 0 {
				t.Fatalf("unexpected quarantine contents after failed rename: entries=%v err=%v", quarantined, err)
			}
		}
	}
}


func TestWALRetentionQuarantineDirectoryCleanupRetryV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "retry-cleanup.wal")
	data := []byte("verified segment whose empty quarantine needs retry")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "retry-cleanup", FileName: filepath.Base(path),
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data),
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	cleanupErr := errors.New("injected empty quarantine removal failure")
	failedCleanup := false
	remove := func(removePath string) error {
		if filepath.Base(filepath.Dir(removePath)) == filepath.Base(dir) &&
			strings.HasPrefix(filepath.Base(removePath), ".wal-retention-quarantine-") &&
			!failedCleanup {
			failedCleanup = true
			return cleanupErr
		}
		return os.Remove(removePath)
	}
	removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
		path, segment, info, renameWALRetentionFileWithIdentityCheckV1(t, info), remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if removed || !errors.Is(err, cleanupErr) {
		t.Fatalf("finalization result removed=%v err=%v, want quarantine cleanup failure", removed, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("segment should remain unlinked while empty quarantine awaits cleanup: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].IsDir() ||
		!strings.HasPrefix(entries[0].Name(), ".wal-retention-quarantine-") {
		t.Fatalf("expected one recoverable empty quarantine directory, got %v", entries)
	}

	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err != nil {
		t.Fatalf("retry did not retire empty quarantine directory: %v", err)
	}
	if found {
		t.Fatal("empty quarantine cleanup reported a recovered segment")
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("empty quarantine directory survived successful retry: %v", entries)
	}
}


func TestWALRetentionQuarantineRecoveryPreservesUnrelatedEntriesV1(t *testing.T) {
	dir := t.TempDir()
	emptyDir := filepath.Join(dir, ".wal-retention-quarantine-empty")
	unrelatedDir := filepath.Join(dir, ".wal-retention-quarantine-unrelated")
	if err := os.Mkdir(emptyDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(unrelatedDir, 0700); err != nil {
		t.Fatal(err)
	}
	unrelatedPath := filepath.Join(unrelatedDir, "another-segment.wal")
	unrelatedData := []byte("belongs to a different retention intent")
	if err := os.WriteFile(unrelatedPath, unrelatedData, 0600); err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "not-present", FileName: "not-present.wal",
		ByteSize: 1, SHA256: sha256.Sum256([]byte("x")),
	}
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err != nil {
		t.Fatalf("recovery of unrelated quarantine entries failed: %v", err)
	}
	if found {
		t.Fatal("recovery reported a segment that was not present")
	}
	if _, err := os.Stat(emptyDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty quarantine directory was not retired: %v", err)
	}
	got, err := os.ReadFile(unrelatedPath)
	if err != nil {
		t.Fatalf("unrelated quarantine entry was removed: %v", err)
	}
	if !bytes.Equal(got, unrelatedData) {
		t.Fatalf("unrelated quarantine entry changed: %q", got)
	}
}


func TestWALRetentionQuarantineRecoveryRejectsDuplicateCandidatesV1(t *testing.T) {
	dir := t.TempDir()
	emptyDir := filepath.Join(dir, ".wal-retention-quarantine-stale-empty")
	if err := os.Mkdir(emptyDir, 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte("same immutable WAL segment duplicated across quarantine directories")
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "duplicate-candidate", FileName: "duplicate-candidate.wal",
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data),
	}
	paths := make([]string, 0, 2)
	for _, suffix := range []string{"one", "two"} {
		quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-"+suffix)
		if err := os.Mkdir(quarantineDir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(quarantineDir, segment.FileName)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || found {
		t.Fatalf("ambiguous duplicate candidates should fail closed: found=%v err=%v", found, err)
	}
	// A non-regular path with the same basename is also an ambiguous
	// candidate and must be counted during the read-only preflight.
	nonRegularDir := filepath.Join(dir, ".wal-retention-quarantine-three")
	if err := os.Mkdir(nonRegularDir, 0700); err != nil {
		t.Fatal(err)
	}
	nonRegularCandidate := filepath.Join(nonRegularDir, segment.FileName)
	if err := os.Mkdir(nonRegularCandidate, 0700); err != nil {
		t.Fatal(err)
	}
	// Re-run with the third candidate present: no regular candidate, directory
	// candidate, or unrelated empty directory may be changed.
	found, err = recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || found {
		t.Fatalf("regular plus non-regular duplicate candidates should fail closed: found=%v err=%v", found, err)
	}
	for _, path := range paths {
		got, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(got, data) {
			t.Fatalf("ambiguous regular candidate %q was changed: data=%q err=%v", path, got, readErr)
		}
	}
	if info, statErr := os.Lstat(nonRegularCandidate); statErr != nil || !info.IsDir() {
		t.Fatalf("ambiguous non-regular candidate was changed: info=%v err=%v", info, statErr)
	}
	if info, statErr := os.Lstat(emptyDir); statErr != nil || !info.IsDir() {
		t.Fatalf("ambiguous preflight should preserve even stale empty quarantine directories: info=%v err=%v", info, statErr)
	}
}


func TestWALRetentionQuarantineRecoveryRejectsNonRegularCandidateV1(t *testing.T) {
	dir := t.TempDir()
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-nonregular")
	if err := os.Mkdir(quarantineDir, 0700); err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(quarantineDir, "nonregular.wal")
	if err := os.Mkdir(candidate, 0700); err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "nonregular-candidate", FileName: filepath.Base(candidate),
		ByteSize: 1, SHA256: sha256.Sum256([]byte("x")),
	}
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || found {
		t.Fatalf("non-regular quarantine candidate should fail closed: found=%v err=%v", found, err)
	}
	info, statErr := os.Lstat(candidate)
	if statErr != nil || !info.IsDir() {
		t.Fatalf("non-regular candidate was not preserved: info=%v err=%v", info, statErr)
	}
}


func TestWALRetentionQuarantineDirectoryDetectionUsesLstatV1(t *testing.T) {
	dir := t.TempDir()
	realDir := filepath.Join(dir, ".wal-retention-quarantine-real")
	requireWALRetentionTestSymlinkSupportV1(t, dir, realDir)
	if err := os.Mkdir(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, filepath.Join(dir, ".wal-retention-quarantine-link")); err != nil {
		t.Fatalf("create quarantine directory symlink after capability probe: %v", err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing-target"), filepath.Join(dir, ".wal-retention-quarantine-dangling")); err != nil {
		t.Fatalf("create dangling quarantine symlink after capability probe: %v", err)
	}
	regularPath := filepath.Join(dir, ".wal-retention-quarantine-regular")
	if err := os.WriteFile(regularPath, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	foundReal, foundLink, foundDangling, foundRegular := false, false, false, false
	for _, entry := range entries {
		isDirectory, detectErr := isWALRetentionQuarantineDirectoryV1(dir, entry)
		if detectErr != nil {
			t.Fatalf("detect quarantine directory %q: %v", entry.Name(), detectErr)
		}
		switch entry.Name() {
		case ".wal-retention-quarantine-real":
			foundReal = isDirectory
		case ".wal-retention-quarantine-link":
			foundLink = isDirectory
		case ".wal-retention-quarantine-dangling":
			foundDangling = isDirectory
		case ".wal-retention-quarantine-regular":
			foundRegular = isDirectory
		}
	}
	if !foundReal {
		t.Fatal("real quarantine directory was not recognized")
	}
	if foundLink {
		t.Fatal("symlink to quarantine directory must not be followed")
	}
	if foundDangling {
		t.Fatal("dangling symlink must not be recognized as a quarantine directory")
	}
	if foundRegular {
		t.Fatal("regular file with quarantine prefix must not be recognized as a directory")
	}
}

func TestWALRetentionQuarantineDirectoryDetectionIgnoresNilAndUnrelatedEntriesV1(t *testing.T) {
	dir := t.TempDir()
	if isDirectory, err := isWALRetentionQuarantineDirectoryV1(dir, nil); err != nil || isDirectory {
		t.Fatalf("nil directory entry should be ignored: isDirectory=%v err=%v", isDirectory, err)
	}
	path := filepath.Join(dir, "ordinary-directory")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		isDirectory, detectErr := isWALRetentionQuarantineDirectoryV1(dir, entry)
		if detectErr != nil || isDirectory {
			t.Fatalf("unrelated directory entry %q should be ignored: isDirectory=%v err=%v", entry.Name(), isDirectory, detectErr)
		}
	}
}

func TestWALRetentionQuarantineRecoveryRejectsSymlinkCandidateV1(t *testing.T) {
	dir := t.TempDir()
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-symlink")
	requireWALRetentionTestSymlinkSupportV1(t, dir, quarantineDir)
	if err := os.Mkdir(quarantineDir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "outside.wal")
	targetData := []byte("outside data must remain untouched")
	if err := os.WriteFile(target, targetData, 0600); err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(quarantineDir, "selected.wal")
	if err := os.Symlink(target, candidate); err != nil {
		t.Fatalf("create quarantine candidate symlink after capability probe: %v", err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "symlink-candidate", FileName: "selected.wal",
		ByteSize: uint64(len(targetData)), SHA256: sha256.Sum256(targetData),
	}
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || found {
		t.Fatalf("symlink quarantine candidate should fail closed: found=%v err=%v", found, err)
	}
	linkInfo, linkErr := os.Lstat(candidate)
	if linkErr != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink candidate was not preserved: info=%v err=%v", linkInfo, linkErr)
	}
	got, readErr := os.ReadFile(target)
	if readErr != nil || !bytes.Equal(got, targetData) {
		t.Fatalf("symlink target was modified: data=%q err=%v", got, readErr)
	}
}

func TestWALRetentionQuarantineRecoveryDoesNotFollowDirectorySymlinkV1(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	requireWALRetentionTestSymlinkSupportV1(t, dir, outsideDir)
	targetData := []byte("external quarantined data must remain untouched")
	target := filepath.Join(outsideDir, "selected.wal")
	if err := os.WriteFile(target, targetData, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, ".wal-retention-quarantine-external")
	if err := os.Symlink(outsideDir, link); err != nil {
		t.Fatalf("create quarantine directory symlink after capability probe: %v", err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "external-symlink-directory", FileName: "selected.wal",
		ByteSize: uint64(len(targetData)), SHA256: sha256.Sum256(targetData),
	}
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err != nil || found {
		t.Fatalf("recovery must ignore symlinked quarantine directories: found=%v err=%v", found, err)
	}
	// A retry must continue to ignore the symlink and must not mutate its target.
	found, err = recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err != nil || found {
		t.Fatalf("repeated recovery must continue to ignore symlinked quarantine directories: found=%v err=%v", found, err)
	}
	got, readErr := os.ReadFile(target)
	if readErr != nil || !bytes.Equal(got, targetData) {
		t.Fatalf("external target was modified through symlink: data=%q err=%v", got, readErr)
	}
	if info, statErr := os.Lstat(link); statErr != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("quarantine symlink was unexpectedly changed: info=%v err=%v", info, statErr)
	}
}

func TestWALRetentionCommittedRetryRejectsUnverifiableAnchorGenerationGapV1(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	created := time.Now().UTC()
	intentProof := ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: "anchor-gap-stream", ThroughSequence: 10, VerifiedFrames: 10,
		WALPrefixHash: [32]byte{0x11}, CheckpointRevision: 4,
		SnapshotRevision: 5, ProofHash: [32]byte{0x12},
	}
	intentAnchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(intentProof, 2, nil, created)
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "anchor-gap-segment", FileName: "anchor-gap-segment.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: 1, SHA256: sha256.Sum256([]byte("x")), SealedAt: created,
	}
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-anchor-gap", Phase: ResourceRecoveryTaskConsumerWALRetentionCommittedV1,
		StreamID: intentProof.StreamID, SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		CheckpointThroughSequence: intentProof.ThroughSequence,
		CheckpointRevision: intentProof.CheckpointRevision,
		SnapshotRevision: intentProof.SnapshotRevision, ProofHash: intentProof.ProofHash,
		Anchor: intentAnchor, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: created, UpdatedAt: created,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil {
		t.Fatal(err)
	}

	// Model a valid, self-consistent later chain head at generation 4 whose
	// generation-3 predecessor is not available. Its non-zero predecessor
	// hash alone cannot prove ancestry from the committed generation-2 anchor.
	predecessorProof := intentProof
	predecessorProof.ThroughSequence = 20
	predecessorProof.WALPrefixHash = [32]byte{0x21}
	predecessorProof.CheckpointRevision = 6
	predecessorProof.SnapshotRevision = 7
	predecessorProof.ProofHash = [32]byte{0x22}
	predecessor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		predecessorProof, 3, &intentAnchor, created.Add(time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}
	currentProof := predecessorProof
	currentProof.ThroughSequence = 30
	currentProof.WALPrefixHash = [32]byte{0x31}
	currentProof.CheckpointRevision = 8
	currentProof.SnapshotRevision = 9
	currentProof.ProofHash = [32]byte{0x32}
	current, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		currentProof, 4, &predecessor, created.Add(2*time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".wal-retention.anchor.json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}

	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err == nil ||
		!strings.Contains(err.Error(), "skips the committed intent generation") {
		t.Fatalf("committed retry accepted an unverifiable anchor generation gap: %v", err)
	}
}

func TestWALRetentionCommittedRetryAcceptsImmediateAnchorSuccessorV1(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	created := time.Now().UTC()
	proof := ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: "anchor-successor-stream", ThroughSequence: 10, VerifiedFrames: 10,
		WALPrefixHash: [32]byte{0x41}, CheckpointRevision: 4,
		SnapshotRevision: 5, ProofHash: [32]byte{0x42},
	}
	intentAnchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, 2, nil, created)
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "anchor-successor-segment", FileName: "anchor-successor-segment.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: 1, SHA256: sha256.Sum256([]byte("x")), SealedAt: created,
	}
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-anchor-successor", Phase: ResourceRecoveryTaskConsumerWALRetentionCommittedV1,
		StreamID: proof.StreamID, SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		CheckpointThroughSequence: proof.ThroughSequence,
		CheckpointRevision: proof.CheckpointRevision, SnapshotRevision: proof.SnapshotRevision,
		ProofHash: proof.ProofHash, Anchor: intentAnchor,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: created, UpdatedAt: created,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	nextProof := proof
	nextProof.ThroughSequence = 20
	nextProof.WALPrefixHash = [32]byte{0x51}
	nextProof.CheckpointRevision = 6
	nextProof.SnapshotRevision = 7
	nextProof.ProofHash = [32]byte{0x52}
	next, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		nextProof, 3, &intentAnchor, created.Add(time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".wal-retention.anchor.json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, store); err != nil {
		t.Fatalf("committed retry rejected a directly linked next-generation Anchor: %v", err)
	}
}

func TestWALRetentionCommittedRetryRejectsWrongImmediateAnchorPredecessorV1(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	created := time.Now().UTC()
	proof := ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: "anchor-wrong-link-stream", ThroughSequence: 10, VerifiedFrames: 10,
		WALPrefixHash: [32]byte{0x61}, CheckpointRevision: 4,
		SnapshotRevision: 5, ProofHash: [32]byte{0x62},
	}
	intentAnchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, 2, nil, created)
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "anchor-wrong-link-segment", FileName: "anchor-wrong-link-segment.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: 1, SHA256: sha256.Sum256([]byte("x")), SealedAt: created,
	}
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-anchor-wrong-link", Phase: ResourceRecoveryTaskConsumerWALRetentionCommittedV1,
		StreamID: proof.StreamID, SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		CheckpointThroughSequence: proof.ThroughSequence,
		CheckpointRevision: proof.CheckpointRevision, SnapshotRevision: proof.SnapshotRevision,
		ProofHash: proof.ProofHash, Anchor: intentAnchor,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: created, UpdatedAt: created,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	// Construct a different but internally valid Generation 2 predecessor
	// with the same stream identity. The Generation 3 head links to that
	// predecessor, not to the committed intent's AnchorHash.
	otherProof := proof
	otherProof.WALPrefixHash = [32]byte{0x71}
	otherProof.ProofHash = [32]byte{0x72}
	otherPredecessor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(otherProof, 2, nil, created)
	if err != nil {
		t.Fatal(err)
	}
	nextProof := proof
	nextProof.ThroughSequence = 20
	nextProof.WALPrefixHash = [32]byte{0x81}
	nextProof.CheckpointRevision = 6
	nextProof.SnapshotRevision = 7
	nextProof.ProofHash = [32]byte{0x82}
	next, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		nextProof, 3, &otherPredecessor, created.Add(time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".wal-retention.anchor.json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	// This regression targets the committed Anchor predecessor check, not
	// platform directory-fsync behavior. Keep filesystem sync deterministic
	// while exercising the real lock, Manifest, and intent validation paths.
	lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	lockOps.syncDirectory = func(string) error { return nil }
	finalizeErr := finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
		ctx, dir, store, os.Rename, os.Remove, func(string) error { return nil },
		nil, os.Lstat, lockOps,
	)
	if finalizeErr == nil ||
		!strings.Contains(finalizeErr.Error(), "does not extend committed intent anchor") {
		t.Fatalf("committed retry accepted an immediate Anchor with the wrong predecessor: %v", finalizeErr)
	}
}

func TestWALRetentionQuarantinePreservesPathReplacementAtRenameBoundaryV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "selected.wal")
	original := []byte("verified original WAL segment")
	replacement := []byte("unverified replacement must not be deleted")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "rename-boundary-race", FileName: filepath.Base(path),
		ByteSize: uint64(len(original)), SHA256: sha256.Sum256(original),
	}
	backup := filepath.Join(dir, "original-inode.wal")
	renameCalls := 0
	renameWithReplacement := func(oldPath, newPath string) error {
		renameCalls++
		if renameCalls == 1 {
			if err := os.Rename(oldPath, backup); err != nil {
				return err
			}
			if err := os.WriteFile(oldPath, replacement, 0600); err != nil {
				return err
			}
		}
		return os.Rename(oldPath, newPath)
	}
	removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
		path, segment, expected, renameWithReplacement, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || removed {
		t.Fatalf("replacement at rename boundary must fail closed: removed=%v err=%v", removed, err)
	}
	gotOriginal, readErr := os.ReadFile(backup)
	if readErr != nil || !bytes.Equal(gotOriginal, original) {
		t.Fatalf("verified original inode was not preserved: data=%q err=%v", gotOriginal, readErr)
	}
	matches, globErr := filepath.Glob(filepath.Join(dir, ".wal-retention-quarantine-*", filepath.Base(path)))
	if globErr != nil || len(matches) != 1 {
		t.Fatalf("unexpected quarantined replacement paths: matches=%v err=%v", matches, globErr)
	}
	gotReplacement, readErr := os.ReadFile(matches[0])
	if readErr != nil || !bytes.Equal(gotReplacement, replacement) {
		t.Fatalf("unverified replacement was not preserved in quarantine: data=%q err=%v", gotReplacement, readErr)
	}
}

func TestWALRetentionQuarantineRehashRejectsInPlaceMutationAfterRenameV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "selected.wal")
	original := []byte("verified bytes before quarantine")
	mutated := []byte("changed bytes after quarantine rename")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "post-rename-mutation", FileName: filepath.Base(path),
		ByteSize: uint64(len(original)), SHA256: sha256.Sum256(original),
	}
	var quarantinePath string
	syncCalls := 0
	syncWithMutation := func(directory string) error {
		syncCalls++
		if strings.Contains(filepath.Base(directory), ".wal-retention-quarantine-") && syncCalls == 1 {
			matches, globErr := filepath.Glob(filepath.Join(directory, filepath.Base(path)))
			if globErr != nil || len(matches) != 1 {
				t.Fatalf("locate quarantined file before final hash: matches=%v err=%v", matches, globErr)
			}
			quarantinePath = matches[0]
			if err := os.WriteFile(quarantinePath, mutated, 0600); err != nil {
				return err
			}
		}
		return syncResourceRecoveryTaskConsumerWALDirectoryV1(directory)
	}
	removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
		path, segment, expected, renameWALRetentionFileWithIdentityCheckV1(t, expected), os.Remove, syncWithMutation,
	)
	if err == nil || removed || !strings.Contains(err.Error(), "does not match immutable size and SHA-256") {
		t.Fatalf("post-rename in-place mutation was not rejected: removed=%v err=%v", removed, err)
	}
	got, readErr := os.ReadFile(quarantinePath)
	if readErr != nil || !bytes.Equal(got, mutated) {
		t.Fatalf("mutated quarantined inode was not preserved for recovery: data=%q err=%v", got, readErr)
	}
	if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("original WAL pathname unexpectedly reappeared: %v", statErr)
	}
}

func TestWALRetentionRecoveryPreservesCandidatesWhenDirectoryBecomesSymlinkV1(t *testing.T) {
	dir := t.TempDir()
	externalDir := filepath.Join(dir, "external-target")
	requireWALRetentionTestSymlinkSupportV1(t, dir, externalDir)
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-race")
	originalDir := filepath.Join(dir, "renamed-original-quarantine")
	if err := os.Mkdir(quarantineDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(externalDir, 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("original quarantined WAL")
	external := []byte("unrelated external file")
	name := "selected.wal"
	if err := os.WriteFile(filepath.Join(quarantineDir, name), original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(externalDir, name), external, 0600); err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "directory-symlink-race", FileName: name,
		ByteSize: uint64(len(original)), SHA256: sha256.Sum256(original),
	}
	swapped := false
	renameWithDirectorySwap := func(oldPath, newPath string) error {
		if !swapped {
			swapped = true
			if err := os.Rename(quarantineDir, originalDir); err != nil {
				return err
			}
			if err := os.Symlink(externalDir, quarantineDir); err != nil {
				return err
			}
			// Abort before the real rename: the helper's cleanup must unlink
			// the substituted symlink, not follow it into the external target.
			return errors.New("injected quarantine directory substitution")
		}
		return os.Rename(oldPath, newPath)
	}
	removed, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, renameWithDirectorySwap, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || removed {
		t.Fatalf("directory replacement must fail closed: removed=%v err=%v", removed, err)
	}
	gotOriginal, readErr := os.ReadFile(filepath.Join(originalDir, name))
	if readErr != nil || !bytes.Equal(gotOriginal, original) {
		t.Fatalf("original quarantine candidate was not preserved: data=%q err=%v", gotOriginal, readErr)
	}
	gotExternal, readErr := os.ReadFile(filepath.Join(externalDir, name))
	if readErr != nil || !bytes.Equal(gotExternal, external) {
		t.Fatalf("external target was changed by recovery: data=%q err=%v", gotExternal, readErr)
	}
	symlinkInfo, statErr := os.Lstat(quarantineDir)
	if statErr != nil || symlinkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("substituted parent symlink should remain untouched: info=%v err=%v", symlinkInfo, statErr)
	}
}

func TestWALRetentionQuarantineCleanupPreservesSubstitutedDirectoryV1(t *testing.T) {
	dir := t.TempDir()
	externalDir := t.TempDir()
	requireWALRetentionTestSymlinkSupportV1(t, dir, externalDir)
	path := filepath.Join(dir, "selected.wal")
	original := []byte("verified WAL segment remains at source")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	quarantineDir := ""
	originalQuarantineDir := ""
	swapped := false
	renameWithDirectorySwap := func(oldPath, newPath string) error {
		if !swapped {
			swapped = true
			quarantineDir = filepath.Dir(newPath)
			originalQuarantineDir = quarantineDir + ".original"
			if err := os.Rename(quarantineDir, originalQuarantineDir); err != nil {
				return err
			}
			if err := os.Symlink(externalDir, quarantineDir); err != nil {
				return err
			}
			return errors.New("injected quarantine directory substitution")
		}
		return os.Rename(oldPath, newPath)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "quarantine-directory-cleanup-race",
		FileName: filepath.Base(path),
		ByteSize: uint64(len(original)),
		SHA256: sha256.Sum256(original),
	}
	removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
		path, segment, expected, renameWithDirectorySwap, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || removed {
		t.Fatalf("substituted quarantine directory must fail closed: removed=%v err=%v", removed, err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(got, original) {
		t.Fatalf("source WAL segment was changed: data=%q err=%v", got, readErr)
	}
	gotInfo, statErr := os.Lstat(quarantineDir)
	if statErr != nil || gotInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("substituted quarantine symlink should be preserved: info=%v err=%v", gotInfo, statErr)
	}
	originalInfo, originalErr := os.Lstat(originalQuarantineDir)
	if originalErr != nil || !originalInfo.IsDir() {
		t.Fatalf("original quarantine directory should be preserved: info=%v err=%v", originalInfo, originalErr)
	}
	entries, readDirErr := os.ReadDir(originalQuarantineDir)
	if readDirErr != nil || len(entries) != 0 {
		t.Fatalf("original quarantine directory should remain empty and intact: entries=%v err=%v", entries, readDirErr)
	}
}


func renameWALRetentionFileWithIdentityCheckV1(t *testing.T, expected os.FileInfo) func(string, string) error {
	t.Helper()
	return func(oldPath, newPath string) error {
		if err := os.Rename(oldPath, newPath); err != nil {
			return err
		}
		moved, err := os.Lstat(newPath)
		if err != nil {
			t.Fatalf("inspect WAL segment immediately after quarantine rename: %v", err)
		}
		if !os.SameFile(expected, moved) {
			t.Skipf("filesystem cannot prove WAL inode identity across the actual quarantine rename; preserving %q", newPath)
		}
		return nil
	}
}

func requireWALRetentionTestSymlinkSupportV1(t *testing.T, directory, target string) {
	t.Helper()
	probe := filepath.Join(directory, ".wal-symlink-capability-probe")
	if err := os.Symlink(target, probe); err != nil {
		t.Skipf("symlink creation unavailable on this platform: %v", err)
	}
	if err := os.Remove(probe); err != nil {
		t.Fatalf("remove symlink capability probe: %v", err)
	}
}

func TestWALRetentionRecoveryCleanupPreservesSubstitutedEmptyDirectoryV1(t *testing.T) {
	dir := t.TempDir()
	externalDir := t.TempDir()
	requireWALRetentionTestSymlinkSupportV1(t, dir, externalDir)
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-empty")
	originalDir := filepath.Join(dir, "original-empty-quarantine")
	if err := os.Mkdir(quarantineDir, 0700); err != nil {
		t.Fatal(err)
	}
	swapped := false
	syncWithDirectorySwap := func(path string) error {
		if path == quarantineDir && !swapped {
			swapped = true
			if err := os.Rename(quarantineDir, originalDir); err != nil {
				return err
			}
			if err := os.Symlink(externalDir, quarantineDir); err != nil {
				return err
			}
			// The original directory sync succeeded immediately before the
			// adversarial replacement; do not sync through the new symlink.
			return nil
		}
		return syncResourceRecoveryTaskConsumerWALDirectoryV1(path)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "empty-quarantine-directory-swap",
		FileName: "selected.wal",
		ByteSize: 1,
		SHA256: sha256.Sum256([]byte("x")),
	}
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove, syncWithDirectorySwap,
	)
	if err == nil || found {
		t.Fatalf("substituted empty quarantine directory must fail closed: found=%v err=%v", found, err)
	}
	linkInfo, statErr := os.Lstat(quarantineDir)
	if statErr != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("replacement symlink should be preserved: info=%v err=%v", linkInfo, statErr)
	}
	originalInfo, statErr := os.Lstat(originalDir)
	if statErr != nil || !originalInfo.IsDir() {
		t.Fatalf("original empty quarantine directory should be preserved: info=%v err=%v", originalInfo, statErr)
	}
	entries, readErr := os.ReadDir(originalDir)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("original quarantine directory should remain empty: entries=%v err=%v", entries, readErr)
	}
}


func TestWALRetentionRecoveryAfterRemovalPreservesSubstitutedDirectoryV1(t *testing.T) {
	dir := t.TempDir()
	externalDir := t.TempDir()
	requireWALRetentionTestSymlinkSupportV1(t, dir, externalDir)
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-candidate")
	originalDir := filepath.Join(dir, "original-quarantine-candidate")
	if err := os.Mkdir(quarantineDir, 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("verified quarantined WAL candidate")
	name := "selected.wal"
	if err := os.WriteFile(filepath.Join(quarantineDir, name), original, 0600); err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "post-removal-directory-swap",
		FileName: name,
		ByteSize: uint64(len(original)),
		SHA256: sha256.Sum256(original),
	}
	swapped := false
	syncWithDirectorySwap := func(path string) error {
		if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(path); err != nil {
			return err
		}
		if path == quarantineDir && !swapped {
			swapped = true
			if err := os.Rename(quarantineDir, originalDir); err != nil {
				return err
			}
			if err := os.Symlink(externalDir, quarantineDir); err != nil {
				return err
			}
		}
		return nil
	}
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove, syncWithDirectorySwap,
	)
	if err == nil || !found {
		t.Fatalf("substituted post-removal directory must be reported after segment removal: found=%v err=%v", found, err)
	}
	linkInfo, statErr := os.Lstat(quarantineDir)
	if statErr != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("replacement symlink should be preserved: info=%v err=%v", linkInfo, statErr)
	}
	originalInfo, statErr := os.Lstat(originalDir)
	if statErr != nil || !originalInfo.IsDir() {
		t.Fatalf("original quarantine directory should be preserved: info=%v err=%v", originalInfo, statErr)
	}
	entries, readErr := os.ReadDir(originalDir)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("original quarantine directory should be empty after segment removal: entries=%v err=%v", entries, readErr)
	}
}

func TestWALRetentionRecoveryProcessesMultipleSegmentsInOneQuarantineDirectoryV1(t *testing.T) {
	dir := t.TempDir()
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-group")
	if err := os.Mkdir(quarantineDir, 0700); err != nil {
		t.Fatal(err)
	}
	payloads := [][]byte{
		[]byte("first selected segment"),
		[]byte("second selected segment"),
		[]byte("third selected segment"),
	}
	segments := make([]ResourceRecoveryTaskConsumerWALSegmentV1, len(payloads))
	for i, payload := range payloads {
		name := fmt.Sprintf("selected-%d.wal", i+1)
		if err := os.WriteFile(filepath.Join(quarantineDir, name), payload, 0600); err != nil {
			t.Fatal(err)
		}
		segments[i] = ResourceRecoveryTaskConsumerWALSegmentV1{
			ID:       fmt.Sprintf("selected-%d", i+1),
			FileName: name,
			ByteSize: uint64(len(payload)),
			SHA256:   sha256.Sum256(payload),
		}
	}

	for i, segment := range segments {
		removed, err := recoverQuarantinedWALRetentionSegmentV1(
			dir, segment, os.Rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
		)
		if err != nil || !removed {
			t.Fatalf("recover segment %q: removed=%v err=%v", segment.ID, removed, err)
		}
		for j, other := range segments {
			path := filepath.Join(quarantineDir, other.FileName)
			_, statErr := os.Lstat(path)
			switch {
			case j <= i && !errors.Is(statErr, os.ErrNotExist):
				t.Fatalf("already recovered segment %q remains: %v", other.ID, statErr)
			case j > i && statErr != nil:
				t.Fatalf("recovery of %q disturbed remaining candidate %q: %v", segment.ID, other.ID, statErr)
			}
		}
	}

	if _, err := os.Lstat(quarantineDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty quarantine directory remains after all candidates recovered: %v", err)
	}
}

func TestWALRetentionRecoveryStopsAtCorruptGroupedCandidateV1(t *testing.T) {
	dir := t.TempDir()
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-mixed")
	if err := os.Mkdir(quarantineDir, 0700); err != nil {
		t.Fatal(err)
	}

	firstData := []byte("first valid grouped segment")
	secondExpected := []byte("second immutable expected bytes")
	secondCorrupt := []byte("second candidate has been corrupted")
	segments := []ResourceRecoveryTaskConsumerWALSegmentV1{
		{
			ID: "grouped-valid-first", FileName: "first.wal",
			ByteSize: uint64(len(firstData)), SHA256: sha256.Sum256(firstData),
		},
		{
			ID: "grouped-corrupt-second", FileName: "second.wal",
			ByteSize: uint64(len(secondExpected)), SHA256: sha256.Sum256(secondExpected),
		},
	}
	if err := os.WriteFile(filepath.Join(quarantineDir, segments[0].FileName), firstData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(quarantineDir, segments[1].FileName), secondCorrupt, 0600); err != nil {
		t.Fatal(err)
	}

	removed, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segments[0], os.Rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err != nil || !removed {
		t.Fatalf("first valid candidate was not recovered: removed=%v err=%v", removed, err)
	}

	removed, err = recoverQuarantinedWALRetentionSegmentV1(
		dir, segments[1], os.Rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || removed {
		t.Fatalf("corrupt later candidate must fail closed: removed=%v err=%v", removed, err)
	}
	if _, err := os.Lstat(filepath.Join(quarantineDir, segments[0].FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("already recovered first candidate reappeared: %v", err)
	}
	got, readErr := os.ReadFile(filepath.Join(quarantineDir, segments[1].FileName))
	if readErr != nil || !bytes.Equal(got, secondCorrupt) {
		t.Fatalf("corrupt second candidate was not preserved: data=%q err=%v", got, readErr)
	}

	// Repair the bytes after the failed pass and retry from the same durable
	// quarantine state. The already recovered first candidate must stay absent.
	if err := os.WriteFile(filepath.Join(quarantineDir, segments[1].FileName), secondExpected, 0600); err != nil {
		t.Fatal(err)
	}
	removed, err = recoverQuarantinedWALRetentionSegmentV1(
		dir, segments[1], os.Rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err != nil || !removed {
		t.Fatalf("recovery retry after repairing candidate failed: removed=%v err=%v", removed, err)
	}
	if _, err := os.Lstat(quarantineDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("quarantine directory remained after successful retry: %v", err)
	}
}



// renameWALTestFileAndRequireStableIdentityV1 checks the filesystem capability
// required by quarantine recovery. Some Windows-compatible temporary filesystems
// do not preserve an os.SameFile identity across a cross-directory rename; the
// production path intentionally fails closed on those filesystems.
func renameWALTestFileAndRequireStableIdentityV1(t *testing.T, oldPath, newPath string, expected os.FileInfo) error {
	t.Helper()
	if err := os.Rename(oldPath, newPath); err != nil {
		return err
	}
	moved, err := os.Lstat(newPath)
	if err != nil {
		return err
	}
	if !os.SameFile(expected, moved) {
		t.Skipf("filesystem does not preserve os.SameFile identity across quarantine rename (%s -> %s); production correctly refuses unverifiable inode", oldPath, newPath)
	}
	return nil
}

func TestWALRetentionRecoveryRetriesAfterQuarantineUnlinkSyncFailureV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "post-unlink-sync.wal")
	data := []byte("verified segment with a post-unlink sync interruption")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "post-unlink-sync", FileName: filepath.Base(path),
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data),
	}

	syncCalls := 0
	syncErr := errors.New("injected quarantine sync failure after unlink")
	syncWithFailure := func(directory string) error {
		syncCalls++
		if syncCalls == 3 {
			return syncErr
		}
		return syncResourceRecoveryTaskConsumerWALDirectoryV1(directory)
	}
	renameWithIdentityCheck := func(oldPath, newPath string) error {
		return renameWALTestFileAndRequireStableIdentityV1(t, oldPath, newPath, expected)
	}
	removed, err := quarantineAndRemoveVerifiedWALSegmentV1(
		path, segment, expected, renameWithIdentityCheck, os.Remove, syncWithFailure,
	)
	if removed || !errors.Is(err, syncErr) {
		t.Fatalf("post-unlink sync interruption returned removed=%v err=%v", removed, err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("segment should remain unlinked after injected post-unlink sync failure: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].IsDir() ||
		!strings.HasPrefix(entries[0].Name(), ".wal-retention-quarantine-") {
		t.Fatalf("expected one retryable empty quarantine directory, got %v", entries)
	}

	recoverySyncErr := errors.New("injected recovery sync failure for empty quarantine")
	failedRecoverySync := func(string) error { return recoverySyncErr }
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove, failedRecoverySync,
	)
	if found || !errors.Is(err, recoverySyncErr) {
		t.Fatalf("recovery must preserve the empty quarantine when its durability sync fails: found=%v err=%v", found, err)
	}
	entries, err = os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("failed recovery sync must leave the empty quarantine available for retry: entries=%v err=%v", entries, err)
	}

	found, err = recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err != nil || found {
		t.Fatalf("retry should retire the empty quarantine without recovering another segment: found=%v err=%v", found, err)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("empty quarantine survived successful retry: %v", entries)
	}
}


func TestWALRetentionRecoveryUsesDirectoryRetirementOperationSeamV1(t *testing.T) {
	dir := t.TempDir()
	quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-empty")
	if err := os.Mkdir(quarantineDir, 0700); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(quarantineDir)
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "directory-retirement-seam", FileName: "not-present.wal",
	}
	injectedErr := errors.New("injected directory retirement failure")
	calls := 0
	removeDirectory := func(path string, got os.FileInfo, syncDirectory func(string) error) error {
		calls++
		if path != quarantineDir || !os.SameFile(expected, got) {
			t.Fatalf("unexpected retirement target path=%q info=%v", path, got)
		}
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			return err
		}
		return injectedErr
	}
	found, err := recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1, removeDirectory,
	)
	if found || !errors.Is(err, injectedErr) || calls != 1 {
		t.Fatalf("directory retirement seam not honored: found=%v calls=%d err=%v", found, calls, err)
	}
	if _, err := os.Lstat(quarantineDir); err != nil {
		t.Fatalf("injected retirement failure must preserve quarantine: %v", err)
	}

	found, err = recoverQuarantinedWALRetentionSegmentV1(
		dir, segment, os.Rename, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
		removeWALRetentionQuarantineDirectoryAtV1,
	)
	if found || err != nil {
		t.Fatalf("retry with platform retirement operation failed: found=%v err=%v", found, err)
	}
	if _, err := os.Lstat(quarantineDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("successful retry should retire quarantine directory: %v", err)
	}
}


func TestWALRetentionFailedQuarantineRenameSyncsRootAfterCleanupV1(t *testing.T) {
	for _, sourcePresent := range []bool{true, false} {
		for _, failSync := range []bool{false, true} {
			t.Run(fmt.Sprintf("source_present_%v/sync_failure_%v", sourcePresent, failSync), func(t *testing.T) {
				dir := t.TempDir()
				data := []byte("source remains after failed quarantine rename")
				path := filepath.Join(dir, "source.wal")
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				expected, err := os.Lstat(path)
				if err != nil {
					t.Fatal(err)
				}
				if !sourcePresent {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				renameErr := os.ErrNotExist
				syncErr := errors.New("injected WAL root sync failure after quarantine cleanup")
				var syncCalls int
				syncDirectory := func(got string) error {
					syncCalls++
					if filepath.Clean(got) != filepath.Clean(dir) {
						t.Fatalf("unexpected sync target %q, want WAL root %q", got, dir)
					}
					if failSync {
						return syncErr
					}
					return nil
				}
				removed, gotErr := quarantineAndRemoveVerifiedWALSegmentV1(
					path,
					ResourceRecoveryTaskConsumerWALSegmentV1{
						ID: "failed-quarantine-rename", FileName: filepath.Base(path),
						ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data),
					},
					expected,
					func(string, string) error { return renameErr },
					os.Remove,
					syncDirectory,
				)
				if removed {
					t.Fatal("failed quarantine rename reported a removed segment")
				}
				if syncCalls != 1 {
					t.Fatalf("WAL root sync calls=%d, want exactly one after temporary directory cleanup", syncCalls)
				}
				switch {
				case failSync:
					if !errors.Is(gotErr, renameErr) || !errors.Is(gotErr, syncErr) {
						t.Fatalf("failed rename and root sync errors were not both retained: %v", gotErr)
					}
				case sourcePresent:
					if !errors.Is(gotErr, renameErr) {
						t.Fatalf("ENOENT rename with an existing source must not be accepted as idempotent success: %v", gotErr)
					}
				case gotErr != nil:
					t.Fatalf("missing source should be an idempotent no-op after durable cleanup: %v", gotErr)
				}
				if sourcePresent {
					got, readErr := os.ReadFile(path)
					if readErr != nil || !bytes.Equal(got, data) {
						t.Fatalf("failed rename changed source file: data=%q err=%v", got, readErr)
					}
				} else if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("missing source unexpectedly reappeared: %v", statErr)
				}
				entries, readErr := os.ReadDir(dir)
				wantEntries := 0
				if sourcePresent {
					wantEntries = 1
				}
				if readErr != nil || len(entries) != wantEntries ||
					(sourcePresent && entries[0].Name() != filepath.Base(path)) {
					t.Fatalf("temporary quarantine directory was not cleaned up: entries=%v err=%v", entries, readErr)
				}
			})
		}
	}
}


func TestWALRetentionFinalizeV1RecoversSourceMovedAfterVerifiedReadBeforeIdentityRecheck(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 1, Payload: []byte("source moved between verified read and final identity recheck"),
	})
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "recheck-disappeared", FileName: "recheck-disappeared.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
	}
	writeRetentionSegmentForFinalizeTestV1(t, dir, segment, data)

	manifest := NewResourceRecoveryTaskConsumerWALManifestV1()
	manifest.Generation = 2
	if err := store.persist(manifest); err != nil {
		t.Fatal(err)
	}
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-recheck-disappeared",
		Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		CheckpointThroughSequence: 1, CheckpointRevision: 4, SnapshotRevision: 5,
		ProofHash: [32]byte{9}, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil {
		t.Fatal(err)
	}

	sourcePath := filepath.Join(dir, segment.FileName)
	expectedSourceInfo, err := os.Lstat(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	var recheckCalls int
	injectedLstat := func(path string) (os.FileInfo, error) {
		if filepath.Clean(path) == filepath.Clean(sourcePath) {
			recheckCalls++
			if recheckCalls == 1 {
				quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-race")
				if err := os.Mkdir(quarantineDir, 0700); err != nil {
					t.Fatalf("create simulated crash quarantine: %v", err)
				}
				if err := renameWALTestFileAndRequireStableIdentityV1(
					t, sourcePath, filepath.Join(quarantineDir, segment.FileName), expectedSourceInfo,
				); err != nil {
					t.Fatalf("move verified source into quarantine: %v", err)
				}
				return nil, os.ErrNotExist
			}
		}
		return os.Lstat(path)
	}
	if err := finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
		ctx, dir, store, os.Rename, os.Remove, func(string) error { return nil }, nil, injectedLstat,
	); err != nil {
		t.Fatalf("finalizer did not recover source moved at identity-recheck boundary: %v", err)
	}
	if recheckCalls != 1 {
		t.Fatalf("injected final source recheck calls=%d, want exactly one", recheckCalls)
	}
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionCommittedV1 {
		t.Fatalf("recovered intent phase=%q, want committed", got.Phase)
	}
	if _, err := os.Lstat(sourcePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original WAL source unexpectedly remains: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".wal-retention-quarantine-") {
			t.Fatalf("quarantine directory remained after verified recovery: %q", entry.Name())
		}
	}
}



func TestWALRetentionFinalizeV1RejectsDifferentInodeWithMatchingContentAtIdentityRecheck(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 1, Payload: []byte("matching content on a different inode must not recover"),
	})
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "recheck-different-inode", FileName: "recheck-disappeared.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
	}
	writeRetentionSegmentForFinalizeTestV1(t, dir, segment, data)

	manifest := NewResourceRecoveryTaskConsumerWALManifestV1()
	manifest.Generation = 2
	if err := store.persist(manifest); err != nil {
		t.Fatal(err)
	}
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-recheck-different-inode",
		Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		CheckpointThroughSequence: 1, CheckpointRevision: 4, SnapshotRevision: 5,
		ProofHash: [32]byte{11}, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil {
		t.Fatal(err)
	}

	sourcePath := filepath.Join(dir, segment.FileName)
	var recheckCalls int
	injectedLstat := func(path string) (os.FileInfo, error) {
		if filepath.Clean(path) == filepath.Clean(sourcePath) {
			recheckCalls++
			if recheckCalls == 1 {
				quarantineDir := filepath.Join(dir, ".wal-retention-quarantine-race")
				if err := os.Mkdir(quarantineDir, 0700); err != nil {
					t.Fatalf("create simulated crash quarantine: %v", err)
				}
				heldPath := filepath.Join(dir, "held-original.wal")
				if err := os.Rename(sourcePath, heldPath); err != nil {
					t.Fatalf("move original verified inode aside: %v", err)
				}
				// Recreate identical bytes under the expected quarantine name,
				// but deliberately use a different inode.
				if err := os.WriteFile(filepath.Join(quarantineDir, segment.FileName), data, 0600); err != nil {
					t.Fatalf("write same-content replacement candidate: %v", err)
				}
				return nil, os.ErrNotExist
			}
		}
		return os.Lstat(path)
	}
	err = finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
		ctx, dir, store, os.Rename, os.Remove, func(string) error { return nil }, nil, injectedLstat,
	)
	if err == nil || !strings.Contains(err.Error(), "does not match the previously verified source identity") {
		t.Fatalf("same-content different inode must be rejected, got %v", err)
	}
	if recheckCalls != 1 {
		t.Fatalf("injected final source recheck calls=%d, want exactly one", recheckCalls)
	}
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 {
		t.Fatalf("identity mismatch advanced intent phase to %q", got.Phase)
	}
	heldPath := filepath.Join(dir, "held-original.wal")
	if _, err := os.Lstat(heldPath); err != nil {
		t.Fatalf("original verified inode should remain untouched: %v", err)
	}
	candidatePath := filepath.Join(dir, ".wal-retention-quarantine-race", segment.FileName)
	candidateData, err := os.ReadFile(candidatePath)
	if err != nil || !bytes.Equal(candidateData, data) {
		t.Fatalf("same-content replacement candidate should be preserved: data=%q err=%v", candidateData, err)
	}
}


func TestWALRetentionFinalizeV1RejectsUnaccountedSourceDisappearanceAtIdentityRecheck(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: 1, Payload: []byte("unaccounted source disappearance must not commit"),
	})
	if err != nil {
		t.Fatal(err)
	}
	segment := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "recheck-unaccounted", FileName: "recheck-unaccounted.wal",
		FirstSequence: 1, LastSequence: 1, FrameCount: 1,
		ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: now,
	}
	writeRetentionSegmentForFinalizeTestV1(t, dir, segment, data)
	manifest := NewResourceRecoveryTaskConsumerWALManifestV1()
	manifest.Generation = 2
	if err := store.persist(manifest); err != nil {
		t.Fatal(err)
	}
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "ret-recheck-unaccounted",
		Phase: ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		StreamID: "stream", SourceManifestGeneration: 1, TargetManifestGeneration: 2,
		CheckpointThroughSequence: 1, CheckpointRevision: 4, SnapshotRevision: 5,
		ProofHash: [32]byte{10}, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{segment},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveWALRetentionFinalizeTestIntentV1(t, ctx, dir, intent); err != nil { t.Fatal(err) }

	sourcePath := filepath.Join(dir, segment.FileName)
	var recheckCalls int
	injectedLstat := func(path string) (os.FileInfo, error) {
		if filepath.Clean(path) == filepath.Clean(sourcePath) {
			recheckCalls++
			if recheckCalls == 1 {
				if err := os.Remove(sourcePath); err != nil {
					t.Fatalf("simulate unaccounted source disappearance: %v", err)
				}
				return nil, os.ErrNotExist
			}
		}
		return os.Lstat(path)
	}
	err = finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
		ctx, dir, store, os.Rename, os.Remove, func(string) error { return nil }, nil, injectedLstat,
	)
	if err == nil || !strings.Contains(err.Error(), "without a recoverable quarantine candidate") {
		t.Fatalf("unaccounted source disappearance must stop finalization, got %v", err)
	}
	if recheckCalls != 1 {
		t.Fatalf("injected final source recheck calls=%d, want exactly one", recheckCalls)
	}
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 {
		t.Fatalf("unaccounted disappearance advanced intent phase to %q", got.Phase)
	}
}
