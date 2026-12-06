package runtime

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func prepareInterruptedWALRotationV1(t *testing.T, phase ResourceRecoveryTaskConsumerWALRotationPhaseV1, createReplacement bool) (context.Context, string, *FileResourceRecoveryTaskConsumerWALManifestStoreV1, ResourceRecoveryTaskConsumerWALRotationIntentV1) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 21, Payload: []byte("twenty-one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 22, Payload: []byte("twenty-two")},
	)
	if err := os.WriteFile(filepath.Join(dir, "active-21.wal"), data, 0600); err != nil { t.Fatal(err) }
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.ActiveSegmentID = "active-21"
	manifest.ActiveFileName = "active-21.wal"
	manifest.ActiveFirstSequence = 21
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }
	sealed := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "active-21", FileName: "active-21.wal", FirstSequence: 21, LastSequence: 22,
		FrameCount: 2, ByteSize: uint64(len(data)), SHA256: sha256.Sum256(data), SealedAt: time.Now().UTC(),
	}
	now := time.Now().UTC()
	intent := ResourceRecoveryTaskConsumerWALRotationIntentV1{
		Version: resourceRecoveryTaskConsumerWALRotationIntentVersionV1,
		RotationID: "rotation-recovery-21", Phase: phase,
		SourceGeneration: manifest.Generation, TargetGeneration: manifest.Generation+1,
		Sealed: sealed, NextActiveSegmentID: "active-23", NextActiveFileName: "active-23.wal",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	if createReplacement {
		if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.NextActiveSegmentID, intent.NextActiveFileName); err != nil { t.Fatal(err) }
	}
	return ctx, dir, store, intent
}

func TestRecoverFileWALRotationV1CompletesPreparedIntent(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, false)
	manifest, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.TargetGeneration || manifest.ActiveSegmentID != intent.NextActiveSegmentID ||
		manifest.ActiveFirstSequence != 23 || len(manifest.Segments) != 1 {
		t.Fatalf("unexpected recovered manifest: %+v", manifest)
	}
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 { t.Fatalf("intent not committed: %s", loaded.Phase) }
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.Sealed); err != nil { t.Fatal(err) }
}

func TestRecoverFileWALRotationV1CompletesActiveCreatedIntent(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifest, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.TargetGeneration || manifest.ActiveFileName != intent.NextActiveFileName {
		t.Fatalf("unexpected recovered manifest: %+v", manifest)
	}
}

func TestRecoverFileWALRotationV1RefusesAmbiguousPreparedReplacement(t *testing.T) {
	ctx, dir, store, _ := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, true)
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery adopted a replacement file whose ownership was ambiguous")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != 1 || manifest.ActiveSegmentID != "active-21" {
		t.Fatalf("ambiguous recovery changed authoritative manifest: %+v", manifest)
	}
}

func TestRecoverFileWALRotationV1FinalizesIntentAfterManifestCAS(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	next := manifest
	next.Generation = intent.TargetGeneration
	next.Segments = append(next.Segments, intent.Sealed)
	next.ActiveSegmentID = intent.NextActiveSegmentID
	next.ActiveFileName = intent.NextActiveFileName
	next.ActiveFirstSequence = intent.Sealed.LastSequence+1
	if err := store.CompareAndSwap(ctx, manifest.Generation, next); err != nil { t.Fatal(err) }

	got, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if got.Generation != intent.TargetGeneration { t.Fatalf("unexpected manifest: %+v", got) }
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		t.Fatalf("intent phase was not finalized after CAS: %s", loaded.Phase)
	}
}


func TestRecoverFileWALRotationV1IsIdempotent(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, false)
	first, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	second, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(first, second) || second.Generation != intent.TargetGeneration {
		t.Fatalf("repeated recovery changed manifest: first=%+v second=%+v", first, second)
	}
}

func TestRecoverFileWALRotationV1DoesNotStealRotationLock(t *testing.T) {
	ctx, dir, store, _ := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationPreparedV1, false)
	lockPath := filepath.Join(dir, ".wal-rotation.lock")
	if err := os.WriteFile(lockPath, []byte("possibly-live-owner"), 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery stole an existing rotation lock")
	}
	if _, err := os.Stat(lockPath); err != nil { t.Fatalf("recovery removed pre-existing lock: %v", err) }
}


func commitWALRotationIntentForRetirementTest(t *testing.T, ctx context.Context, dir string, store *FileResourceRecoveryTaskConsumerWALManifestStoreV1, intent ResourceRecoveryTaskConsumerWALRotationIntentV1) {
	t.Helper()
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	next := manifest
	next.Generation = intent.TargetGeneration
	next.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), manifest.Segments...), intent.Sealed)
	next.ActiveSegmentID = intent.NextActiveSegmentID
	next.ActiveFileName = intent.NextActiveFileName
	next.ActiveFirstSequence = intent.Sealed.LastSequence+1
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.NextActiveSegmentID, intent.NextActiveFileName); err != nil { t.Fatal(err) }
	if err := store.CompareAndSwap(ctx, manifest.Generation, next); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = time.Now().UTC()
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
}

func TestRetireCommittedWALRotationIntentV1RemovesOnlyProvenCommit(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, false)
	commitWALRotationIntentForRetirementTest(t, ctx, dir, store, intent)
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err != nil { t.Fatal(err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); !os.IsNotExist(err) {
		t.Fatalf("committed intent was not retired: %v", err)
	}
	// Retirement is idempotent after the journal entry has been removed.
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err != nil { t.Fatal(err) }
}

func TestRetireCommittedWALRotationIntentV1PreservesUnprovenIntent(t *testing.T) {
	ctx, dir, store, _ := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, false)
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err == nil {
		t.Fatal("retired an intent not proven committed by the manifest")
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("unproven intent was removed: %v", err)
	}
}

func TestRetireCommittedWALRotationIntentV1DoesNotStealLock(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, false)
	commitWALRotationIntentForRetirementTest(t, ctx, dir, store, intent)
	lockPath := filepath.Join(dir, ".wal-rotation.lock")
	if err := os.WriteFile(lockPath, []byte("possibly-live-owner"), 0600); err != nil { t.Fatal(err) }
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err == nil {
		t.Fatal("retirement stole an existing rotation lock")
	}
	if _, err := os.Stat(lockPath); err != nil { t.Fatalf("retirement removed pre-existing lock: %v", err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("retirement removed committed intent despite lock conflict: %v", err)
	}
}


func TestRecoverFileWALRotationV1RejectsSealedDigestMismatchWithoutPublishing(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	sealedPath := filepath.Join(dir, intent.Sealed.FileName)
	data, err := os.ReadFile(sealedPath)
	if err != nil { t.Fatal(err) }
	data[len(data)-1] ^= 0xff
	if err := os.WriteFile(sealedPath, data, 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted a sealed WAL digest mismatch")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.SourceGeneration || manifest.ActiveSegmentID != intent.Sealed.ID {
		t.Fatalf("digest failure changed authoritative manifest: %+v", manifest)
	}
}

func TestRecoverFileWALRotationV1RejectsUnexpectedManifestGeneration(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation = intent.TargetGeneration + 1
	if err := store.CompareAndSwap(ctx, intent.SourceGeneration, manifest); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted an unrelated manifest generation")
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != intent.TargetGeneration+1 {
		t.Fatalf("recovery modified unrelated manifest generation: %+v", persisted)
	}
}

func TestRecoverFileWALRotationV1RejectsNonEmptyReplacementActive(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	activePath := filepath.Join(dir, intent.NextActiveFileName)
	if err := os.WriteFile(activePath, []byte("unexpected"), 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery accepted a replacement active file containing data")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.SourceGeneration {
		t.Fatalf("non-empty replacement rejection changed manifest: %+v", manifest)
	}
}

func TestRecoverFileWALRotationV1RefusesOldActiveWriterLock(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	lockPath := filepath.Join(dir, intent.Sealed.FileName) + ".lock"
	if err := os.WriteFile(lockPath, []byte("writer"), 0600); err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery proceeded while old active writer lock existed")
	}
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if manifest.Generation != intent.SourceGeneration {
		t.Fatalf("writer-lock rejection changed manifest: %+v", manifest)
	}
}
