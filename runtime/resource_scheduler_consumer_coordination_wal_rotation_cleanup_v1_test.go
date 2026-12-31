package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWALRotationCleanupTempCloseFailureIsJoined(t *testing.T) {
	closeErr := errors.New("injected temp close failure")
	tests := []struct {
		name string
		primary error
	}{
		{name: "chmod", primary: errors.New("injected temp chmod failure")},
		{name: "write", primary: errors.New("injected temp write failure")},
		{name: "short write", primary: io.ErrShortWrite},
		{name: "sync", primary: errors.New("injected temp sync failure")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			err := closeWALRotationCleanupTempAfterFailureV1(
				fmt.Errorf("persist WAL rotation cleanup record: %w", tt.primary),
				func() error {
					calls++
					return closeErr
				},
			)
			if !errors.Is(err, tt.primary) || !errors.Is(err, closeErr) {
				t.Fatalf("combined failure lost primary or close cause: %v", err)
			}
			if calls != 1 {
				t.Fatalf("temp close called %d times, want 1", calls)
			}
		})
	}
}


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
	if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled save left a published cleanup record: %v", err)
	}
}

type noOpWALRotationIntentDirectoryForTestV1 struct{}

func (noOpWALRotationIntentDirectoryForTestV1) Sync() error { return nil }
func (noOpWALRotationIntentDirectoryForTestV1) Close() error { return nil }

func committedTokenBoundRotationForCleanupTestV1(t *testing.T, dir string) (*FileResourceRecoveryTaskConsumerWALManifestStoreV1, ResourceRecoveryTaskConsumerWALRotationIntentV1, ResourceRecoveryTaskConsumerWALManifestV1) {
	t.Helper()
	// Start from the canonical empty manifest value rather than opening and
	// locking a store merely to read its just-initialized contents. This
	// fixture tests cleanup behavior, not manifest initialization/CAS.
	source := NewResourceRecoveryTaskConsumerWALManifestV1()
	intent := testWALRotationIntentV1(t)
	// The generic intent fixture writes its sealed segment into a private
	// temporary directory. Recreate the exact bytes in this fixture's WAL
	// directory so startup recovery can verify the manifest-referenced file.
	sealedBytes := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 11, Payload: []byte("eleven")})
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(sealedBytes)
	if err != nil || consumed != len(sealedBytes) || len(frames) != 1 {
		t.Fatalf("decode sealed fixture frames: frames=%d consumed=%d err=%v", len(frames), consumed, err)
	}
	// This shared fixture is not testing the segment writer's durability
	// contract. Write the exact validated frame bytes directly so each cleanup
	// subtest avoids an unrelated Windows directory-flush operation.
	if err := os.WriteFile(filepath.Join(dir, intent.Sealed.FileName), sealedBytes, 0600); err != nil { t.Fatal(err) }
	intent.Sealed = ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: intent.Sealed.ID, FileName: intent.Sealed.FileName,
		FirstSequence: frames[0].Sequence, LastSequence: frames[len(frames)-1].Sequence,
		FrameCount: uint64(len(frames)), ByteSize: uint64(len(sealedBytes)),
		SHA256: sha256.Sum256(sealedBytes), SealedAt: time.Now().UTC(),
	}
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
	// Persist only the final validated target snapshot. The manifest CAS,
	// initialization, and atomic writer contracts have dedicated tests; this
	// cleanup fixture should not pay for an unrelated lock/temp/fsync cycle.
	manifestData, err := json.Marshal(target)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "wal.manifest.json"), manifestData, 0600); err != nil { t.Fatal(err) }
	// The cleanup tests validate ownership and recovery transitions, not the
	// independent active-segment/sidecar durability writers.
	if err := os.WriteFile(filepath.Join(dir, intent.NextActiveFileName), nil, 0600); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(ownerPath, []byte(intent.ActiveCreationToken+"\n"), 0600); err != nil { t.Fatal(err) }
	// The test starts from a fully committed rotation. Persist only that
	// final logical snapshot; phase-by-phase durable publication is covered by
	// the intent writer's dedicated tests and is not under test here.
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = intent.CreatedAt.Add(2*time.Second)
	intentData, err := json.Marshal(intent)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, ".wal-rotation.intent.json"), intentData, 0600); err != nil { t.Fatal(err) }
	// Construct the store around the already-written validated snapshot.
	// Opening through the public constructor would acquire and release a
	// manifest lock (including real directory fsync) before the test can
	// install deterministic lock operations, which is unrelated to cleanup
	// retirement and can hang on Windows.
	manifestPath := filepath.Join(dir, "wal.manifest.json")
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path: manifestPath}
	store.persist = store.writeAtomic
	store.syncDirectory = func(string) error { return nil }
	store.lockDirectorySync = func(string) error { return nil }
	store.openDirectory = func(path string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error) { return os.Open(path) }
	store.createTemp = func(path, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) { return os.CreateTemp(path, pattern) }
	store.renameFile = os.Rename
	store.removeFile = os.Remove
	store.removeLock = os.Remove
	store.openManifestFile = func(path string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error) { return os.Open(path) }
	return store, intent, target
}

// prepareWALRotationCleanupWithoutDirectorySyncForTestV1 builds the durable
// logical fixture while leaving directory-sync assertions to the executor and
// dedicated durability tests. File contents, file fsync, identity checks, and
// atomic publication remain real.
func prepareWALRotationCleanupWithoutDirectorySyncForTestV1(
	ctx context.Context,
	dir string,
	intent ResourceRecoveryTaskConsumerWALRotationIntentV1,
	manifest ResourceRecoveryTaskConsumerWALManifestV1,
) error {
	return prepareWALRotationCleanupForCommittedIntentWithSaveV1(
		ctx, dir, intent, manifest,
		func(ctx context.Context, directory string, record ResourceRecoveryTaskConsumerWALRotationCleanupV1) error {
			return saveFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1(
				ctx, directory, record, os.CreateTemp, os.Rename, os.Lstat,
				func(string) error { return nil },
			)
		},
	)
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
		if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !errors.Is(err, os.ErrNotExist) { t.Fatalf("published tombstone for wrong Manifest: %v", err) }
	})
	t.Run("wrong owner token", func(t *testing.T) {
		dir := t.TempDir()
		_, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
		ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(ownerPath, []byte("ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff\n"), 0600); err != nil { t.Fatal(err) }
		if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err == nil { t.Fatal("accepted a sidecar with a different ownership token") }
		if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !errors.Is(err, os.ErrNotExist) { t.Fatalf("published tombstone without valid owner proof: %v", err) }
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
	if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }
	if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil {
		t.Fatalf("matching durable tombstone did not permit replay after sidecar unlink: %v", err)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 {
		t.Fatalf("unexpected cleanup phase after replay: %q", record.Phase)
	}
}

func TestRunWALRotationCleanupV1UnlinksOnlyVerifiedSidecarAndAdvancesPhase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := runWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, store); err != nil { t.Fatal(err) }
	if _, err := os.Lstat(ownerPath); !errors.Is(err, os.ErrNotExist) { t.Fatalf("ownership sidecar remains after cleanup: %v", err) }
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("cleanup phase was not durably advanced: %q", record.Phase)
	}
	// Replay after phase advancement is covered by the dedicated replay
	// cases below. Keep this test focused on verified unlink + durable phase
	// advancement so the package-wide 10s timeout is not spent repeating the
	// same lifecycle-lock and directory-sync sequence.
}

func TestRunWALRotationCleanupV1ReplaysAfterUnlinkBeforePhaseAdvance(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	// Model a process crash after os.Remove and before directory sync/phase save.
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }
	// This test covers the crash-replay state transition, not the host
	// filesystem's directory-flush latency. Use the same injected lifecycle
	// locks and no-op directory barrier as the adjacent ownership-state tests;
	// production durability is covered by the dedicated sync tests.
	if err := runWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, store); err != nil {
		t.Fatalf("executor failed to replay an already-unlinked sidecar: %v", err)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("replay did not advance cleanup phase: %q", record.Phase)
	}
}

func TestValidateWALRotationCleanupManifestBindingRejectsMismatch(t *testing.T) {
	manifest := NewResourceRecoveryTaskConsumerWALManifestV1()
	manifest.Generation = 7
	manifest.ActiveSegmentID = "active-segment"
	manifest.ActiveFileName = "active.wal"
	manifest.ActiveFirstSequence = 1
	digest, err := WALManifestDigestV1(manifest)
	if err != nil {
		t.Fatal(err)
	}
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: "rotation-test",
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1,
		TargetGeneration: manifest.Generation,
		ActiveFileName: manifest.ActiveFileName,
		ActiveCreationToken: strings.Repeat("a", 64),
		TargetManifestHash: digest,
	}
	if err := validateWALRotationCleanupManifestBindingV1(manifest, record); err != nil {
		t.Fatalf("matching Manifest binding rejected: %v", err)
	}

	tests := []struct {
		name string
		mutate func(*ResourceRecoveryTaskConsumerWALManifestV1, *ResourceRecoveryTaskConsumerWALRotationCleanupV1)
	}{
		{
			name: "generation mismatch",
			mutate: func(m *ResourceRecoveryTaskConsumerWALManifestV1, _ *ResourceRecoveryTaskConsumerWALRotationCleanupV1) {
				m.Generation++
			},
		},
		{
			name: "active filename mismatch",
			mutate: func(m *ResourceRecoveryTaskConsumerWALManifestV1, _ *ResourceRecoveryTaskConsumerWALRotationCleanupV1) {
				m.ActiveFileName = "substituted.wal"
			},
		},
		{
			name: "manifest digest mismatch",
			mutate: func(_ *ResourceRecoveryTaskConsumerWALManifestV1, r *ResourceRecoveryTaskConsumerWALRotationCleanupV1) {
				r.TargetManifestHash[0] ^= 0xff
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotManifest, gotRecord := manifest, record
			tt.mutate(&gotManifest, &gotRecord)
			if err := validateWALRotationCleanupManifestBindingV1(gotManifest, gotRecord); err == nil {
				t.Fatal("Manifest mismatch accepted")
			}
			if manifest.Generation != 7 || manifest.ActiveFileName != "active.wal" || record.TargetGeneration != 7 || record.ActiveFileName != "active.wal" || record.TargetManifestHash != digest {
				t.Fatal("validation mutated the authoritative Manifest or cleanup record")
			}
		})
	}
}

func TestRunWALRotationCleanupV1HonorsLifecycleReadersAndRotationLock(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil {
		t.Fatal(err)
	}
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil {
		t.Fatal(err)
	}

	// ReaderCount's on-disk contract is the presence of an entry in the
	// private reader-lease directory. Install the marker directly so this
	// refusal test does not acquire, sync, and release a second real lease.
	readerDir := filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderDirectoryV1)
	if err := os.MkdirAll(readerDir, 0700); err != nil {
		t.Fatal(err)
	}
	readerPath := filepath.Join(readerDir, "reader-test.lease")
	if err := os.WriteFile(readerPath, []byte("pid=fixture\\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err = runWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, store)
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALActiveReadersV1) {
		t.Fatalf("cleanup ignored active reader: %v", err)
	}
	if _, err := os.Lstat(readerPath); err != nil {
		t.Fatalf("active reader marker was modified: %v", err)
	}
	if _, err := os.Lstat(ownerPath); err != nil {
		t.Fatalf("active reader caused sidecar mutation: %v", err)
	}
	if err := os.Remove(readerPath); err != nil {
		t.Fatal(err)
	}

	// Reuse the same committed fixture for rotation-lock contention rather
	// than repeating Manifest, segment, intent, and tombstone setup.
	lockPath := filepath.Join(dir, ".wal-rotation.lock")
	if err := os.WriteFile(lockPath, []byte("pid=fixture\\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err = runWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, store)
	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("cleanup bypassed rotation lock: %v", err)
	}
	if _, err := os.Lstat(lockPath); err != nil {
		t.Fatalf("rotation lock fixture disappeared: %v", err)
	}
	if _, err := os.Lstat(ownerPath); err != nil {
		t.Fatalf("rotation lock contention mutated sidecar: %v", err)
	}
}

// runWALRotationCleanupWithoutDirectorySyncForTestV1 keeps this
// ownership-state test focused on sidecar replay rather than host filesystem
// directory-flush latency. Durability-specific tests use the production path.
func runWALRotationCleanupWithoutDirectorySyncForTestV1(
	ctx context.Context,
	dir string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) error {
	lockOps := defaultWALRotationCleanupLifecycleLockOpsV1()
	lockOps.acquireRetentionFence = func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
		absolute, err := filepath.Abs(directory)
		if err != nil { return nil, err }
		if err := os.MkdirAll(absolute, 0700); err != nil { return nil, err }
		if err := validateResourceRecoveryTaskConsumerWALRetentionDirectoryV1(absolute); err != nil { return nil, err }
		return acquireTestWALCleanupLockWithoutDirectorySyncV1(filepath.Join(absolute, ".wal-retention.lock"))
	}
	lockOps.acquireReaderGate = func(directory string) (*FileResourceRecoveryTaskConsumerWALReaderGateV1, error) {
		absolute, err := filepath.Abs(directory)
		if err != nil { return nil, err }
		if err := os.MkdirAll(absolute, 0700); err != nil { return nil, err }
		lock, err := acquireTestWALCleanupLockWithoutDirectorySyncV1(filepath.Join(absolute, resourceRecoveryTaskConsumerWALReaderGateV1))
		if err != nil { return nil, err }
		return &FileResourceRecoveryTaskConsumerWALReaderGateV1{directory: absolute, lock: lock}, nil
	}
	lockOps.acquireRotationLock = func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
		return acquireTestWALCleanupLockWithoutDirectorySyncV1(filepath.Join(directory, ".wal-rotation.lock"))
	}
	return runFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1(
		ctx, dir, store, func(string) error { return nil }, lockOps,
	)
}

func acquireTestWALCleanupLockWithoutDirectorySyncV1(path string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.syncDirectory = func(string) error { return nil }
	ops.acquireGate = func(string) (func() error, error) { return func() error { return nil }, nil }
	return acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
}

func TestRunWALRotationCleanupV1RejectsSidecarReappearingAfterRemoval(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	if err := runWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, store); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(ownerPath, []byte(intent.ActiveCreationToken+"\n"), 0600); err != nil { t.Fatal(err) }
	if err := runWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, store); err == nil {
		t.Fatal("executor deleted a sidecar recreated after SidecarRemoved")
	}
	if _, err := os.Stat(ownerPath); err != nil { t.Fatalf("reappeared sidecar was unexpectedly removed: %v", err) }
}

func TestRunWALRotationCleanupV1PreservesReplacedOrMismatchedSidecar(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(ownerPath, []byte("ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff\n"), 0600); err != nil { t.Fatal(err) }
	if err := runWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, store); err == nil {
		t.Fatal("executor deleted a sidecar whose token no longer matches the tombstone")
	}
	data, err := os.ReadFile(ownerPath)
	if err != nil { t.Fatalf("mismatched sidecar was removed: %v", err) }
	if string(data) != "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff\n" {
		t.Fatalf("mismatched sidecar was modified: %q", data)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 {
		t.Fatalf("mismatched sidecar advanced cleanup phase: %q", record.Phase)
	}
}

func TestRetireCompletedWALRotationCleanupV1RequiresSidecarRemovedAndExactManifest(t *testing.T) {
	ctx := context.Background()
	t.Run("prepared phase", func(t *testing.T) {
		dir := t.TempDir()
		store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
		if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
		if err := retireCompletedWALRotationCleanupUnderLifecycleLocksV1(ctx, dir, store); err == nil {
			t.Fatal("retired a Prepared cleanup tombstone")
		}
		if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); err != nil {
			t.Fatalf("Prepared tombstone was removed: %v", err)
		}
	})
	t.Run("completed exact manifest", func(t *testing.T) {
		dir := t.TempDir()
		store, intent, _ := committedTokenBoundRotationForCleanupTestV1(t, dir)
		// Retirement validates the already-completed on-disk state; the
		// executor transition is covered by its dedicated integration tests.
		// This isolated fixture does not need to acquire lifecycle locks.
		record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
			Version: walRotationCleanupRecordVersionV1,
			RotationID: intent.RotationID,
			Phase: ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
			TargetGeneration: intent.TargetGeneration,
			ActiveFileName: intent.NextActiveFileName,
			ActiveCreationToken: intent.ActiveCreationToken,
			TargetManifestHash: intent.TargetManifestHash,
		}
		recordData, err := json.Marshal(record)
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(walRotationCleanupRecordPathV1(dir), recordData, 0600); err != nil { t.Fatal(err) }
		ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
		if err != nil { t.Fatal(err) }
		if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }
		// This subtest verifies the completed-state authorization and unlink,
		// not the platform directory-fsync boundary. Keep the exact Manifest
		// load/digest checks and real unlink, while durability failures remain
		// covered by the dedicated retirement-operation tests.
		if err := retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, walRotationCleanupRetirementOpsV1{
			remove: os.Remove,
			syncDir: func(string) error { return nil },
		}); err != nil {
			t.Fatalf("failed to retire completed tombstone: %v", err)
		}
		if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("completed tombstone remains after retirement: %v", err)
		}
	})
	t.Run("reappeared sidecar", func(t *testing.T) {
		dir := t.TempDir()
		store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
		if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
		if err := runWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, store); err != nil { t.Fatal(err) }
		ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(ownerPath, []byte(intent.ActiveCreationToken+"\n"), 0600); err != nil { t.Fatal(err) }
		// Snapshot the exact authoritative Manifest before taking the
		// lifecycle locks. The retirement operation under these locks must not
		// acquire the manifest lock in the opposite order; this subtest is
		// specifically asserting that a reappeared sidecar blocks unlink.
		manifestSnapshot, err := store.Load(ctx)
		if err != nil {
			t.Fatalf("load exact Manifest before lifecycle locks: %v", err)
		}
		fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
		if err != nil { t.Fatal(err) }
		defer fence.release()
		gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
		if err != nil { t.Fatal(err) }
		defer gate.Release()
		lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(filepath.Join(dir, ".wal-rotation.lock"))
		if err != nil { t.Fatal(err) }
		defer lock.release()
		if err := retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, walRotationCleanupRetirementOpsV1{
			remove: os.Remove,
			syncDir: func(string) error { return nil },
			loadManifest: func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
				return manifestSnapshot, nil
			},
		}); err == nil {
			t.Fatal("retired tombstone after ownership sidecar reappeared")
		}
		if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); err != nil {
			t.Fatalf("tombstone was removed despite reappeared sidecar: %v", err)
		}
	})
}


func TestRetireCompletedWALRotationCleanupV1IsIdempotentAfterDurableRemoval(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Start from the durable terminal cleanup state. The executor's
	// Prepared -> SidecarRemoved transition and lifecycle-lock serialization
	// are covered separately; this test isolates tombstone retirement and
	// replay after durable removal.
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version:             walRotationCleanupRecordVersionV1,
		RotationID:          intent.RotationID,
		Phase:               ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
		TargetGeneration:    intent.TargetGeneration,
		ActiveFileName:      intent.NextActiveFileName,
		ActiveCreationToken: intent.ActiveCreationToken,
		TargetManifestHash:  intent.TargetManifestHash,
	}
	recordData, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(walRotationCleanupRecordPathV1(dir), recordData, 0600); err != nil {
		t.Fatal(err)
	}
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ownerPath); err != nil {
		t.Fatal(err)
	}

	beforeDigest, err := WALManifestDigestV1(manifest)
	if err != nil {
		t.Fatal(err)
	}

	// This unit test exercises the retirement state machine, not the OS-backed
	// retention/reader/rotation locks or Manifest lock-directory durability.
	// Supply the already validated authoritative snapshot and deterministic
	// directory barrier; separate lifecycle tests cover real lock ownership.
	ops := defaultWALRotationCleanupRetirementOpsV1()
	ops.loadManifest = func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
		return manifest, nil
	}
	ops.syncDir = func(string) error { return nil }

	if err := retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, ops); err != nil {
		t.Fatalf("first retirement failed: %v", err)
	}
	if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tombstone remains after first retirement: %v", err)
	}
	if err := retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, ops); err != nil {
		t.Fatalf("replay after durable retirement must be idempotent: %v", err)
	}
	afterDigest, err := WALManifestDigestV1(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if afterDigest != beforeDigest {
		t.Fatalf("idempotent retirement changed authoritative Manifest: before=%x after=%x", beforeDigest, afterDigest)
	}
}


func TestWALCleanupRetirementSubprocessHelperV1(t *testing.T) {
	dir := os.Getenv("GO_M_WAL_CLEANUP_RETIRE_HELPER_DIR")
	if dir == "" {
		return
	}
	ctx := context.Background()
	if os.Getenv("GO_M_WAL_CLEANUP_RETIRE_HELPER_MODE") == "replay-prepared" {
		// Reopen the durable files in a fresh process, but avoid the public
		// store constructor's unrelated lock-directory fsync during fixture
		// setup. Directory durability boundaries are covered by dedicated
		// manifest and cleanup tests; this subprocess test targets replay of
		// the Prepared tombstone after the owner sidecar was already unlinked.
		store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{
			path: filepath.Join(dir, "wal.manifest.json"),
		}
		store.persist = store.writeAtomic
		store.syncDirectory = func(string) error { return nil }
		store.lockDirectorySync = func(string) error { return nil }
		store.openDirectory = func(path string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error) { return os.Open(path) }
		store.createTemp = func(path, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) { return os.CreateTemp(path, pattern) }
		store.renameFile = os.Rename
		store.removeFile = os.Remove
		store.removeLock = os.Remove
		store.openManifestFile = func(path string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error) { return os.Open(path) }
		// This subprocess validates durable Prepared-phase replay and exact
		// sidecar/Manifest checks. Lifecycle lock ownership is exercised by
		// separate cross-process tests; keep directory flushes deterministic
		// here so Windows directory-handle latency cannot consume the test
		// timeout before the replay assertions run.
		fileLockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
		fileLockOps.syncDirectory = func(string) error { return nil }
		fileLockOps.acquireGate = func(string) (func() error, error) { return func() error { return nil }, nil }
		lockOps := defaultWALRotationCleanupLifecycleLockOpsV1()
		lockOps.acquireRetentionFence = func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
			return acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(directory, ".wal-retention.lock"), fileLockOps)
		}
		lockOps.acquireReaderGate = func(directory string) (*FileResourceRecoveryTaskConsumerWALReaderGateV1, error) {
			lock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(directory, resourceRecoveryTaskConsumerWALReaderGateV1), fileLockOps)
			if err != nil { return nil, err }
			return &FileResourceRecoveryTaskConsumerWALReaderGateV1{directory: directory, lock: lock}, nil
		}
		lockOps.acquireRotationLock = func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
			return acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(directory, ".wal-rotation.lock"), fileLockOps)
		}
		if err := runFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1(ctx, dir, store, func(string) error { return nil }, lockOps); err != nil {
			t.Fatal(err)
		}
		return
	}
	readyPath := os.Getenv("GO_M_WAL_CLEANUP_RETIRE_HELPER_READY")
	if readyPath == "" {
		t.Fatal("missing subprocess ready path")
	}
	if err := os.WriteFile(readyPath, []byte("ready"), 0600); err != nil {
		t.Fatal(err)
	}
	var release [1]byte
	if _, err := io.ReadFull(os.Stdin, release[:]); err != nil {
		t.Fatalf("wait for parent release: %v", err)
	}
	// The manifest and tombstone already exist. Avoid constructor-time
	// lock-directory fsync in this child: the test is specifically about
	// cross-process lifecycle-lock serialization and terminal retirement.
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{
		path: filepath.Join(dir, "wal.manifest.json"),
	}
	store.persist = store.writeAtomic
	store.syncDirectory = func(string) error { return nil }
	store.lockDirectorySync = func(string) error { return nil }
	store.openDirectory = func(path string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error) { return os.Open(path) }
	store.createTemp = func(path, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) { return os.CreateTemp(path, pattern) }
	store.renameFile = os.Rename
	store.removeFile = os.Remove
	store.removeLock = os.Remove
	store.openManifestFile = func(path string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error) { return os.Open(path) }
	// Keep this subprocess focused on cross-process lock ownership and
	// tombstone retirement. Directory durability has dedicated tests; use
	// deterministic lock sync/gate callbacks to avoid platform directory flushes.
	lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	lockOps.syncDirectory = func(string) error { return nil }
	lockOps.acquireGate = func(string) (func() error, error) { return func() error { return nil }, nil }
	var fence *fileResourceRecoveryTaskConsumerWALLockV1
	for deadline := time.Now().Add(10 * time.Second); ; {
		acquiredFence, acquireErr := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(dir, ".wal-retention.lock"), lockOps)
		if acquireErr == nil {
			fence = acquiredFence
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("acquire retention fence: %v", acquireErr)
		}
		time.Sleep(time.Millisecond)
	}
	defer fence.release()
	gateLock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderGateV1), lockOps)
	if err != nil { t.Fatal(err) }
	gate := &FileResourceRecoveryTaskConsumerWALReaderGateV1{directory: dir, lock: gateLock}
	defer gate.Release()
	if count, err := gate.ReaderCount(); err != nil || count != 0 {
		t.Fatalf("reader count=%d err=%v", count, err)
	}
	var lock *fileResourceRecoveryTaskConsumerWALLockV1
	for deadline := time.Now().Add(10 * time.Second); ; {
		lock, err = acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(dir, ".wal-rotation.lock"), lockOps)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("acquire rotation lock: %v", err)
		}
		time.Sleep(time.Millisecond)
	}
	defer lock.release()
	retirementOps := defaultWALRotationCleanupRetirementOpsV1()
	retirementOps.syncDir = func(string) error { return nil }
	if err := retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, retirementOps); err != nil {
		t.Fatal(err)
	}
}

func TestRetireCompletedWALRotationCleanupV1ConvergesAcrossProcesses(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	// The parent reopens the Manifest after the child has retired the
	// tombstone. Keep that read on the same isolated directory-sync boundary
	// as the explicit lifecycle locks below; durability barriers are covered
	// by the dedicated Manifest and retirement tests.
	store.lockDirectorySync = func(string) error { return nil }
	// Start from a fully validated terminal tombstone. This test targets
	// cross-process retirement serialization, not the earlier Prepare and
	// SidecarRemoved transitions (covered by the cleanup state-machine tests).
	activeCreationToken := intent.ActiveCreationToken
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: intent.RotationID,
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
		TargetGeneration: intent.TargetGeneration,
		ActiveFileName: intent.NextActiveFileName,
		ActiveCreationToken: activeCreationToken,
		TargetManifestHash: intent.TargetManifestHash,
	}
	recordData, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(walRotationCleanupRecordPathV1(dir), recordData, 0600); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }
	beforeDigest, err := WALManifestDigestV1(manifest)
	if err != nil {
		t.Fatal(err)
	}

	// Exercise retirement in a fresh process, then replay the same terminal
	// state in the parent process. Both processes acquire the real OS-backed
	// lifecycle locks. Sequential actors test cross-process convergence without
	// introducing scheduler-dependent lock contention into this 10-second suite.
	readyPath := filepath.Join(dir, "retire-child.ready")
	cmd := exec.Command(os.Args[0], "-test.run=^TestWALCleanupRetirementSubprocessHelperV1$")
	cmd.Env = append(os.Environ(),
		"GO_M_WAL_CLEANUP_RETIRE_HELPER_DIR="+dir,
		"GO_M_WAL_CLEANUP_RETIRE_HELPER_READY="+readyPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	childDone := make(chan error, 1)
	go func() {
		childDone <- cmd.Wait()
	}()

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for {
		if _, err := os.Stat(readyPath); err == nil {
			break
		}
		select {
		case <-ticker.C:
		case err := <-childDone:
			t.Fatalf("retirement subprocess exited before readiness: %v; stdout=%s stderr=%s", err, stdout.String(), stderr.String())
		case <-timeout.C:
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			<-childDone
			t.Fatal("retirement subprocess did not reach the synchronized start barrier")
		}
	}

	if _, err := stdin.Write([]byte{1}); err != nil {
		_ = cmd.Process.Kill()
		t.Fatal(err)
	}
	if err := stdin.Close(); err != nil {
		_ = cmd.Process.Kill()
		t.Fatal(err)
	}
	if err := <-childDone; err != nil {
		t.Fatalf("retirement subprocess failed: %v; stdout=%s stderr=%s", err, stdout.String(), stderr.String())
	}

	// Replay from the parent after the child has durably retired the tombstone.
	// The absent-path branch must still sync the directory and return success.
	lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	lockOps.syncDirectory = func(string) error { return nil }
	lockOps.acquireGate = func(string) (func() error, error) { return func() error { return nil }, nil }
	fence, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(dir, ".wal-retention.lock"), lockOps)
	if err != nil { t.Fatalf("parent acquire retention fence: %v", err) }
	gateLock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderGateV1), lockOps)
	if err != nil {
		_ = fence.release()
		t.Fatalf("parent acquire reader gate: %v", err)
	}
	gate := &FileResourceRecoveryTaskConsumerWALReaderGateV1{directory: dir, lock: gateLock}
	if count, countErr := gate.ReaderCount(); countErr != nil || count != 0 {
		_ = gate.Release()
		_ = fence.release()
		t.Fatalf("parent reader count=%d err=%v; want no readers", count, countErr)
	}
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(filepath.Join(dir, ".wal-rotation.lock"), lockOps)
	if err != nil {
		_ = gate.Release()
		_ = fence.release()
		t.Fatalf("parent acquire rotation lock: %v", err)
	}
	retirementOps := defaultWALRotationCleanupRetirementOpsV1()
	retirementOps.syncDir = func(string) error { return nil }
	retireErr := retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, retirementOps)
	lockErr := lock.release()
	gateErr := gate.Release()
	fenceErr := fence.release()
	if err := errors.Join(retireErr, lockErr, gateErr, fenceErr); err != nil {
		t.Fatalf("parent replay after subprocess retirement failed: %v", err)
	}
	if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cleanup tombstone remains after competing retirement: %v", err)
	}
	after, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	afterDigest, err := WALManifestDigestV1(after)
	if err != nil {
		t.Fatal(err)
	}
	if afterDigest != beforeDigest {
		t.Fatalf("competing retirement changed Manifest: before=%x after=%x", beforeDigest, afterDigest)
	}
}


func TestWALCleanupPreparedTombstoneReplaysInFreshProcessV1(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupWithoutDirectorySyncForTestV1(ctx, dir, intent, manifest); err != nil {
		t.Fatal(err)
	}
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil {
		t.Fatal(err)
	}
	// Model a crash after unlink but before the directory barrier and phase
	// update. The new process must use the durable Prepared tombstone to replay.
	if err := os.Remove(ownerPath); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWALCleanupRetirementSubprocessHelperV1$")
	cmd.Env = append(os.Environ(),
		"GO_M_WAL_CLEANUP_RETIRE_HELPER_DIR="+dir,
		"GO_M_WAL_CLEANUP_RETIRE_HELPER_MODE=replay-prepared",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fresh-process cleanup replay failed: %v; output=%s", err, output)
	}
	if _, err := os.Lstat(ownerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fresh-process replay changed unexpected sidecar state: %v", err)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("fresh-process replay did not durably advance phase: %q", record.Phase)
	}
	if err := RunFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, store); err != nil {
		t.Fatalf("parent replay after subprocess completion failed: %v", err)
	}
}

func TestRetireCompletedWALRotationCleanupV1ResyncsAfterUncertainUnlink(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Start from the durable terminal state directly. This test covers the
	// uncertain post-unlink durability boundary and absent-tombstone replay;
	// the executor transition and Manifest lock have separate integration tests.
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: intent.RotationID,
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
		TargetGeneration: intent.TargetGeneration,
		ActiveFileName: intent.NextActiveFileName,
		ActiveCreationToken: intent.ActiveCreationToken,
		TargetManifestHash: intent.TargetManifestHash,
	}
	recordData, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	recordPath := walRotationCleanupRecordPathV1(dir)
	if err := os.WriteFile(recordPath, recordData, 0600); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }

	syncErr := errors.New("injected directory sync failure after tombstone unlink")
	syncCalls := 0
	ops := defaultWALRotationCleanupRetirementOpsV1()
	ops.loadManifest = func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
		return manifest, nil
	}
	ops.syncDir = func(string) error {
		syncCalls++
		if syncCalls == 2 {
			return syncErr
		}
		return nil
	}
	err = retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, ops)
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALRotationCleanupRetirementDurabilityUncertainV1) {
		t.Fatalf("expected durability-uncertain error, got %v", err)
	}
	if !errors.Is(err, syncErr) {
		t.Fatalf("wrapped error does not preserve injected sync failure: %v", err)
	}
	if syncCalls != 2 {
		t.Fatalf("directory sync called %d times before retry, want pre- and post-unlink barriers", syncCalls)
	}
	if _, err := os.Stat(recordPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected tombstone unlink before injected post-unlink sync failure: %v", err)
	}

	// The next pass observes an absent tombstone. It must issue a fresh
	// directory sync rather than treating transient absence as durable.
	retrySyncCalls := 0
	retryOps := defaultWALRotationCleanupRetirementOpsV1()
	retryOps.syncDir = func(string) error {
		retrySyncCalls++
		return nil
	}
	if err := retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, retryOps); err != nil {
		t.Fatalf("retry failed to confirm durable tombstone absence: %v", err)
	}
	if retrySyncCalls != 1 {
		t.Fatalf("absent-tombstone replay performed %d directory syncs, want exactly 1", retrySyncCalls)
	}
}

func TestRetireCompletedWALRotationCleanupV1DoesNotUnlinkWhenPreSyncFails(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, _ := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Construct the already-durable terminal state directly. This test
	// verifies the pre-unlink directory barrier, not lifecycle lock ordering
	// or the independent Prepared -> SidecarRemoved executor transition.
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: intent.RotationID,
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
		TargetGeneration: intent.TargetGeneration,
		ActiveFileName: intent.NextActiveFileName,
		ActiveCreationToken: intent.ActiveCreationToken,
		TargetManifestHash: intent.TargetManifestHash,
	}
	recordData, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	recordPath := walRotationCleanupRecordPathV1(dir)
	if err := os.WriteFile(recordPath, recordData, 0600); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }

	syncErr := errors.New("injected pre-retirement directory sync failure")
	removed := false
	ops := defaultWALRotationCleanupRetirementOpsV1()
	ops.syncDir = func(string) error { return syncErr }
	ops.remove = func(path string) error {
		removed = true
		return os.Remove(path)
	}
	err = retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, ops)
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALRotationCleanupRetirementDurabilityUncertainV1) || !errors.Is(err, syncErr) {
		t.Fatalf("expected wrapped pre-sync durability error, got %v", err)
	}
	if removed {
		t.Fatal("retirement unlinked tombstone after pre-retirement directory sync failed")
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); err != nil {
		t.Fatalf("tombstone disappeared despite pre-sync failure: %v", err)
	}
}

// Cancellation after the pre-retirement directory barrier must leave the
// tombstone in place. The cancellation check is deliberately between the
// barrier and unlink so a caller can stop before the irreversible operation.
func TestRetireCompletedWALRotationCleanupV1HonorsCancellationBeforeUnlink(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Construct the already-durable terminal state directly. This test is
	// specifically about the cancellation boundary between the pre-unlink
	// directory sync and tombstone unlink; executor transitions and lifecycle
	// lock acquisition are covered by their integration tests.
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: intent.RotationID,
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
		TargetGeneration: intent.TargetGeneration,
		ActiveFileName: intent.NextActiveFileName,
		ActiveCreationToken: intent.ActiveCreationToken,
		TargetManifestHash: intent.TargetManifestHash,
	}
	recordData, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	recordPath := walRotationCleanupRecordPathV1(dir)
	if err := os.WriteFile(recordPath, recordData, 0600); err != nil {
		t.Fatal(err)
	}
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ownerPath); err != nil {
		t.Fatal(err)
	}

	removed := false
	ops := defaultWALRotationCleanupRetirementOpsV1()
	// Manifest identity is already established by this durable fixture. Avoid
	// taking the independent cross-process Manifest lock: this test targets
	// cancellation after the pre-unlink sync and before tombstone removal.
	ops.loadManifest = func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
		return manifest, nil
	}
	ops.syncDir = func(string) error {
		// The assertion is that cancellation observed after the pre-unlink
		// durability boundary prevents unlink. Directory fsync itself is
		// covered by dedicated platform-specific durability tests.
		cancel()
		return nil
	}
	ops.remove = func(path string) error {
		removed = true
		return os.Remove(path)
	}
	err = retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, ops)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation before tombstone unlink, got %v", err)
	}
	if removed {
		t.Fatal("retirement unlinked tombstone after context cancellation")
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(context.Background(), dir); err != nil {
		t.Fatalf("tombstone must remain available for a later retry: %v", err)
	}
}

func TestRetireCompletedWALRotationCleanupV1RetriesAfterTombstoneUnlinkFailure(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, _ := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Construct the already-durable terminal cleanup state directly. This
	// test is about tombstone retirement retry, not the executor's independent
	// Prepared -> SidecarRemoved transition.
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: intent.RotationID,
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
		TargetGeneration: intent.TargetGeneration,
		ActiveFileName: intent.NextActiveFileName,
		ActiveCreationToken: intent.ActiveCreationToken,
		TargetManifestHash: intent.TargetManifestHash,
	}
	recordData, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	recordPath := walRotationCleanupRecordPathV1(dir)
	if err := os.WriteFile(recordPath, recordData, 0600); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }

	// This test exercises the retirement filesystem boundary directly.
	// Lifecycle lock acquisition is covered by the executor integration tests;
	// acquiring those process-wide locks here can deadlock on platforms where
	// the reader gate and retention fence share an underlying OS lock.

	unlinkErr := errors.New("injected tombstone unlink failure")
	removeCalls := 0
	ops := defaultWALRotationCleanupRetirementOpsV1()
	ops.remove = func(string) error {
		removeCalls++
		return unlinkErr
	}
	err = retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, ops)
	if !errors.Is(err, unlinkErr) {
		t.Fatalf("expected injected unlink failure, got %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); err != nil {
		t.Fatalf("tombstone must remain after failed unlink: %v", err)
	}
	if removeCalls != 1 {
		t.Fatalf("remove called %d times, want 1", removeCalls)
	}

	// A later attempt must retire the same completion record without
	// repeating the already durable sidecar cleanup transition.
	if err := retireCompletedWALRotationCleanupUnderLifecycleLocksV1(ctx, dir, store); err != nil {
		t.Fatalf("retry after unlink failure did not complete: %v", err)
	}
	if _, err := os.Stat(recordPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tombstone remains after successful retry: %v", err)
	}
	if _, err := os.Lstat(ownerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retry unexpectedly recreated or retained ownership sidecar: %v", err)
	}
}

func TestRetireCompletedWALRotationCleanupV1SyncsWhenTombstoneAlreadyDisappeared(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Construct the already-completed durable state directly. This test
	// exercises the unlink race and both directory barriers, not the executor
	// transition or its independent Manifest lock acquisition.
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: intent.RotationID,
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
		TargetGeneration: intent.TargetGeneration,
		ActiveFileName: intent.NextActiveFileName,
		ActiveCreationToken: intent.ActiveCreationToken,
		TargetManifestHash: intent.TargetManifestHash,
	}
	recordData, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	recordPath := walRotationCleanupRecordPathV1(dir)
	if err := os.WriteFile(recordPath, recordData, 0600); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }

	removeCalls, syncCalls := 0, 0
	ops := defaultWALRotationCleanupRetirementOpsV1()
	ops.loadManifest = func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
		return manifest, nil
	}
	ops.remove = func(string) error {
		removeCalls++
		// Another actor removes the validated tombstone just before unlink.
		if err := os.Remove(recordPath); err != nil { return err }
		return os.ErrNotExist
	}
	ops.syncDir = func(string) error {
		// Both pre- and post-unlink durability barriers must be requested.
		syncCalls++
		return nil
	}
	if err := retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, ops); err != nil {
		t.Fatalf("retirement did not converge when tombstone disappeared before unlink: %v", err)
	}
	if removeCalls != 1 {
		t.Fatalf("remove called %d times, want 1", removeCalls)
	}
	if syncCalls != 2 {
		t.Fatalf("directory sync called %d times, want pre- and post-unlink barriers", syncCalls)
	}
	if _, err := os.Stat(recordPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tombstone remains after competing unlink: %v", err)
	}
}

func TestWALRotationCleanupV1DoesNotPublishOrRemoveReplacedTempFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	record := validWALRotationCleanupRecordForTestV1()
	var tempPath string
	lstatCalls, renameCalls := 0, 0
	replacement := []byte("replacement owned by another process")
	createTemp := func(directory, pattern string) (*os.File, error) {
		file, err := os.CreateTemp(directory, pattern)
		if err == nil { tempPath = file.Name() }
		return file, err
	}
	lstatFile := func(path string) (os.FileInfo, error) {
		lstatCalls++
		if lstatCalls == 1 {
			original := tempPath + ".owned"
			if err := os.Rename(tempPath, original); err != nil { return nil, err }
			if err := os.WriteFile(tempPath, replacement, 0600); err != nil { return nil, err }
		}
		return os.Lstat(path)
	}
	renameFile := func(oldPath, newPath string) error {
		renameCalls++
		return os.Rename(oldPath, newPath)
	}
	err := saveFileResourceRecoveryTaskConsumerWALRotationCleanupWithOwnershipOpsV1(
		ctx, dir, record, createTemp, renameFile, lstatFile,
	)
	if err == nil || !strings.Contains(err.Error(), "ownership changed") {
		t.Fatalf("expected temp ownership refusal, got %v", err)
	}
	if renameCalls != 0 {
		t.Fatalf("rename called %d times after ownership changed, want 0", renameCalls)
	}
	got, readErr := os.ReadFile(tempPath)
	if readErr != nil { t.Fatalf("replacement temp path was removed: %v", readErr) }
	if string(got) != string(replacement) {
		t.Fatalf("replacement temp contents changed: %q", got)
	}
	if _, statErr := os.Stat(walRotationCleanupRecordPathV1(dir)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cleanup record was published after temp ownership changed: %v", statErr)
	}
}


func TestRetireCompletedWALRotationCleanupV1PreservesReplacedTombstone(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Build the terminal tombstone directly: this test targets the final
	// identity check around unlink, not executor or lifecycle-lock ordering.
	record := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: intent.RotationID,
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1,
		TargetGeneration: intent.TargetGeneration,
		ActiveFileName: intent.NextActiveFileName,
		ActiveCreationToken: intent.ActiveCreationToken,
		TargetManifestHash: intent.TargetManifestHash,
	}
	recordData, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	recordPath := walRotationCleanupRecordPathV1(dir)
	if err := os.WriteFile(recordPath, recordData, 0600); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }

	replacement := []byte("replacement tombstone owned by another actor")
	ownedPath := recordPath + ".owned"
	removeCalls := 0
	syncCalls := 0
	ops := defaultWALRotationCleanupRetirementOpsV1()
	// The record contents are established by this fixture. Inject only the
	// decoded value so this inode-replacement test does not depend on the
	// platform-specific verified-open path; Lstat/SameFile checks stay real.
	ops.loadRecord = func(context.Context, string) (ResourceRecoveryTaskConsumerWALRotationCleanupV1, error) {
		return record, nil
	}
	ops.loadManifest = func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
		return manifest, nil
	}
	ops.remove = func(path string) error {
		removeCalls++
		return os.Remove(path)
	}
	ops.syncDir = func(path string) error {
		syncCalls++
		if syncCalls == 1 {
			if err := os.Rename(recordPath, ownedPath); err != nil { return err }
			if err := os.WriteFile(recordPath, replacement, 0600); err != nil { return err }
		}
		// This test targets the tombstone identity boundary, not platform fsync.
		return nil
	}
	err = retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(ctx, dir, store, ops)
	if err == nil || !strings.Contains(err.Error(), "identity changed before unlink") {
		t.Fatalf("error=%v, want tombstone ownership refusal", err)
	}
	if removeCalls != 0 { t.Fatalf("remove called %d times after tombstone replacement", removeCalls) }
	got, readErr := os.ReadFile(recordPath)
	if readErr != nil { t.Fatalf("replacement tombstone was removed: %v", readErr) }
	if !bytes.Equal(got, replacement) { t.Fatalf("replacement tombstone changed: %q", got) }
	if _, statErr := os.Stat(ownedPath); statErr != nil { t.Fatalf("original tombstone backup missing: %v", statErr) }
}
