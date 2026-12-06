package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRotateFileWALV1SealsAndPublishesReplacementActive(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	initial, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }

	activeName := "active-1.wal"
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 7, Payload: []byte("seven")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 8, Payload: []byte("eight")},
	)
	if err := os.WriteFile(filepath.Join(dir, activeName), data, 0600); err != nil { t.Fatal(err) }
	initial.Generation++
	initial.ActiveSegmentID = "active-1"
	initial.ActiveFileName = activeName
	initial.ActiveFirstSequence = 7
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }

	got, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir,
		"active-1", "active-1.wal", "active-2", "active-2.wal")
	if err != nil { t.Fatal(err) }
	if got.Generation != 2 || len(got.Segments) != 1 || got.ActiveSegmentID != "active-2" ||
		got.ActiveFirstSequence != 9 {
		t.Fatalf("unexpected rotated manifest: %+v", got)
	}
	if got.Segments[0].FirstSequence != 7 || got.Segments[0].LastSequence != 8 || got.Segments[0].FrameCount != 2 {
		t.Fatalf("unexpected sealed segment metadata: %+v", got.Segments[0])
	}
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, got.Segments[0]); err != nil { t.Fatal(err) }
	newInfo, err := os.Stat(filepath.Join(dir, "active-2.wal"))
	if err != nil { t.Fatal(err) }
	if newInfo.Size() != 0 { t.Fatalf("new active segment is not empty: %d bytes", newInfo.Size()) }
	if _, err := os.Stat(filepath.Join(dir, activeName)); err != nil {
		t.Fatalf("sealed segment file was not preserved in place: %v", err)
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(got, persisted) { t.Fatalf("persisted manifest differs: got=%+v want=%+v", persisted, got) }

	intent, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if intent.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 || intent.TargetGeneration != got.Generation || intent.NextActiveSegmentID != got.ActiveSegmentID {
		t.Fatalf("rotation intent does not record committed transition: %+v", intent)
	}}


func TestRotateFileWALV1RefusesLiveWriterLock(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.ActiveSegmentID = "active-1"
	manifest.ActiveFileName = "active-1.wal"
	manifest.ActiveFirstSequence = 1
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("one")})
	if err := os.WriteFile(filepath.Join(dir, "active-1.wal"), data, 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "active-1.wal.lock"), []byte("writer"), 0600); err != nil { t.Fatal(err) }

	if _, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir,
		"active-1", "active-1.wal", "active-2", "active-2.wal"); err == nil {
		t.Fatal("rotation proceeded while active WAL writer lock existed")
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != manifest.Generation || persisted.ActiveSegmentID != "active-1" {
		t.Fatalf("writer-lock rejection changed manifest: %+v", persisted)
	}
}

func TestRotateFileWALV1RejectsCorruptActiveWithoutPublishing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.ActiveSegmentID = "active-1"
	manifest.ActiveFileName = "active-1.wal"
	manifest.ActiveFirstSequence = 1
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "active-1.wal"), []byte("torn-frame"), 0600); err != nil { t.Fatal(err) }

	if _, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir,
		"active-1", "active-1.wal", "active-2", "active-2.wal"); err == nil {
		t.Fatal("rotation accepted a corrupt active WAL stream")
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != manifest.Generation || persisted.ActiveSegmentID != "active-1" || len(persisted.Segments) != 0 {
		t.Fatalf("failed rotation changed manifest: %+v", persisted)
	}
	if _, err := os.Stat(filepath.Join(dir, "active-1.wal")); err != nil {
		t.Fatalf("failed rotation removed the still-authoritative active file: %v", err)
	}
}
