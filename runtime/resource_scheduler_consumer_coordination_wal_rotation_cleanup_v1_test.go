package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func validWALRotationCleanupRecordForTestV1() ResourceRecoveryTaskConsumerWALRotationCleanupV1 {
	return ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: "rotation-cleanup-1",
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1,
		TargetGeneration: 9,
		ActiveFileName: "active-9.wal",
		ActiveCreationToken: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		TargetManifestHash: [32]byte{1, 2, 3},
	}
}

func TestWALRotationCleanupRecordV1RoundTripAndMonotonicPhase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	record := validWALRotationCleanupRecordForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err != nil { t.Fatal(err) }
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded != record { t.Fatalf("round-trip mismatch: got=%+v want=%+v", loaded, record) }
	record.Phase = ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err != nil { t.Fatal(err) }
	loaded, err = LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 { t.Fatalf("phase not advanced: %q", loaded.Phase) }
}

func TestWALRotationCleanupRecordV1RejectsIdentityMutationAndPhaseRegression(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	record := validWALRotationCleanupRecordForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err != nil { t.Fatal(err) }
	changed := record
	changed.ActiveFileName = "other.wal"
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, changed); err == nil { t.Fatal("accepted cleanup identity mutation") }
	advanced := record
	advanced.Phase = ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, advanced); err != nil { t.Fatal(err) }
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err == nil { t.Fatal("accepted cleanup phase regression") }
}

func TestWALRotationCleanupRecordV1RejectsUnsafeOrAmbiguousInput(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	record := validWALRotationCleanupRecordForTestV1()
	record.ActiveFileName = "../active.wal"
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err == nil { t.Fatal("accepted path traversal") }
	record = validWALRotationCleanupRecordForTestV1()
	record.TargetManifestHash = [32]byte{}
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err == nil { t.Fatal("accepted missing target manifest digest") }
	if err := os.WriteFile(walRotationCleanupRecordPathV1(dir), []byte("{\"version\":1,\"version\":1}"), 0600); err != nil { t.Fatal(err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); err == nil { t.Fatal("accepted duplicate JSON keys") }
	if _, err := os.Stat(filepath.Join(dir, ".wal-rotation.cleanup.json")); err != nil { t.Fatal(err) }
}

func TestWALRotationCleanupRecordV1HonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir := t.TempDir()
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, validWALRotationCleanupRecordForTestV1()); err == nil {
		t.Fatal("published cleanup record with canceled context")
	}
	if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !os.IsNotExist(err) {
		t.Fatalf("canceled save left a published cleanup record: %v", err)
	}
}

func committedTokenBoundRotationForCleanupTestV1(t *testing.T, dir string) (*FileResourceRecoveryTaskConsumerWALManifestStoreV1, ResourceRecoveryTaskConsumerWALRotationIntentV1, ResourceRecoveryTaskConsumerWALManifestV1) {
	t.Helper()
	ctx := context.Background()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	source, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	intent := testWALRotationIntentV1(t)
	intent.SourceGeneration = source.Generation
	intent.TargetGeneration = source.Generation + 1
	intent.ActiveCreationToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	target := source
	target.Generation = intent.TargetGeneration
	target.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), source.Segments...), intent.Sealed)
	target.ActiveSegmentID = intent.NextActiveSegmentID
	target.ActiveFileName = intent.NextActiveFileName
	target.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	intent.SourceManifestHash, err = WALManifestDigestV1(source)
	if err != nil { t.Fatal(err) }
	intent.TargetManifestHash, err = WALManifestDigestV1(target)
	if err != nil { t.Fatal(err) }
	if err := store.CompareAndSwap(ctx, source.Generation, target); err != nil { t.Fatal(err) }
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.NextActiveSegmentID, intent.NextActiveFileName); err != nil { t.Fatal(err) }
	if err := persistWALActiveCreationOwnerV1(dir, intent.NextActiveFileName, intent.ActiveCreationToken); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationPreparedV1
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = intent.CreatedAt.Add(2*time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	return store, intent, target
}

func TestPrepareWALRotationCleanupV1BindsCommittedIntentAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	_, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	first, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if first.RotationID != intent.RotationID || first.TargetGeneration != intent.TargetGeneration ||
		first.ActiveFileName != intent.NextActiveFileName || first.ActiveCreationToken != intent.ActiveCreationToken ||
		first.TargetManifestHash != intent.TargetManifestHash || first.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 {
		t.Fatalf("cleanup tombstone does not bind committed intent: %+v", first)
	}
	if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err != nil { t.Fatalf("idempotent prepare failed: %v", err) }
	second, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if second != first { t.Fatalf("idempotent prepare changed tombstone: before=%+v after=%+v", first, second) }
}

func TestPrepareWALRotationCleanupV1RejectsWrongManifestOrOwnership(t *testing.T) {
	ctx := context.Background()
	t.Run("wrong manifest", func(t *testing.T) {
		dir := t.TempDir()
		_, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
		manifest.Generation++
		if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err == nil { t.Fatal("accepted a different target Manifest") }
		if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !os.IsNotExist(err) { t.Fatalf("published tombstone for wrong Manifest: %v", err) }
	})
	t.Run("wrong owner token", func(t *testing.T) {
		dir := t.TempDir()
		_, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
		ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(ownerPath, []byte("ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff\\n"), 0600); err != nil { t.Fatal(err) }
		if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err == nil { t.Fatal("accepted a sidecar with a different ownership token") }
		if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !os.IsNotExist(err) { t.Fatalf("published tombstone without valid owner proof: %v", err) }
	})
}

func TestClearCommittedRotationPersistsCleanupTombstoneBeforeIntentUnlink(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, _ := committedTokenBoundRotationForCleanupTestV1(t, dir)
	removeErr := errors.New("injected intent unlink failure")
	ops := defaultWALRotationIntentFileOpsV1()
	ops.remove = func(path string) error {
		record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
		if err != nil { t.Fatalf("cleanup tombstone was not durable before intent unlink: %v", err) }
		if record.RotationID != intent.RotationID { t.Fatalf("wrong tombstone rotation ID: %q", record.RotationID) }
		return removeErr
	}
	err := clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, store, ops)
	if !errors.Is(err, removeErr) { t.Fatalf("expected injected unlink error, got %v", err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil { t.Fatalf("intent should remain after failed unlink: %v", err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); err != nil { t.Fatalf("cleanup tombstone should survive failed intent unlink: %v", err) }
}

func TestPrepareWALRotationCleanupV1ReplaysAfterSidecarUnlink(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	_, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }
	if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err != nil {
		t.Fatalf("matching durable tombstone did not permit replay after sidecar unlink: %v", err)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 {
		t.Fatalf("unexpected cleanup phase after replay: %q", record.Phase)
	}
}
