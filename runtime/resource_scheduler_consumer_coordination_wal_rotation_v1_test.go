package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
	}
	if intent.ActiveCreationToken == "" {
		t.Fatal("rotation intent omitted replacement active creation token")
	}
	if err := verifyWALActiveCreationOwnerV1(dir, intent.NextActiveFileName, intent.ActiveCreationToken); err != nil {
		t.Fatalf("replacement active ownership proof is invalid: %v", err)
	}
}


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


// This exercises the real writer-owned lock rather than manufacturing a
// sibling lock file: rotation must fail while the writer can still append,
// and must succeed after that writer has closed and released ownership.
func TestRotateFileWALV1FencesRealWriterLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.ActiveSegmentID = "active-1"
	manifest.ActiveFileName = "active-1.wal"
	manifest.ActiveFirstSequence = 1
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }

	activePath := filepath.Join(dir, manifest.ActiveFileName)
	writer, err := OpenFileResourceRecoveryTaskConsumerWALV1(activePath)
	if err != nil { t.Fatal(err) }
	if seq, err := writer.Append([]byte("first")); err != nil || seq != 1 {
		t.Fatalf("first append sequence=%d err=%v", seq, err)
	}
	if _, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir,
		"active-1", "active-1.wal", "active-2", "active-2.wal"); err == nil {
		t.Fatal("rotation succeeded while the real WAL writer still owned the active path")
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != manifest.Generation || persisted.ActiveSegmentID != "active-1" {
		t.Fatalf("rejected rotation changed manifest: %+v", persisted)
	}
	if seq, err := writer.Append([]byte("second")); err != nil || seq != 2 {
		t.Fatalf("writer could not continue after rejected rotation: sequence=%d err=%v", seq, err)
	}
	if err := writer.Close(); err != nil { t.Fatal(err) }

	rotated, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir,
		"active-1", "active-1.wal", "active-2", "active-2.wal")
	if err != nil { t.Fatalf("rotation after writer close failed: %v", err) }
	if rotated.Generation != manifest.Generation+1 || rotated.ActiveSegmentID != "active-2" ||
		len(rotated.Segments) != 1 || rotated.Segments[0].LastSequence != 2 {
		t.Fatalf("rotation did not seal both acknowledged frames: %+v", rotated)
	}
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, rotated.Segments[0]); err != nil { t.Fatal(err) }
}

// Rotation's active-path fence uses the same O_EXCL sibling lock as the
// writer. A writer started after the fence is installed must fail closed.
func TestWALV1WriterCannotOpenWhileRotationOwnsActiveFence(t *testing.T) {
	dir := t.TempDir()
	activePath := filepath.Join(dir, "active-1.wal")
	if err := os.WriteFile(activePath, encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("one")},
	), 0600); err != nil { t.Fatal(err) }
	fencePath := activePath + ".lock"
	fence, err := os.OpenFile(fencePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil { t.Fatal(err) }
	if err := fence.Sync(); err != nil { _ = fence.Close(); t.Fatal(err) }
	if err := fence.Close(); err != nil { t.Fatal(err) }

	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(activePath); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLocked) {
		t.Fatalf("writer opened while rotation fence existed: %v", err)
	}
	if _, err := os.Stat(fencePath); err != nil {
		t.Fatalf("failed writer open removed rotation-owned fence: %v", err)
	}
	if err := os.Remove(fencePath); err != nil { t.Fatal(err) }
	writer, err := OpenFileResourceRecoveryTaskConsumerWALV1(activePath)
	if err != nil { t.Fatalf("writer could not open after fence release: %v", err) }
	if err := writer.Close(); err != nil { t.Fatal(err) }
}


func TestRotateFileWALV1PreservesContiguousHistoryAcrossMultipleRotations(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil {
		t.Fatal(err)
	}

	manifest, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	firstData := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 2, Payload: []byte("two")},
	)
	if err := os.WriteFile(filepath.Join(dir, "active-1.wal"), firstData, 0600); err != nil {
		t.Fatal(err)
	}
	manifest.Generation++
	manifest.ActiveSegmentID = "active-1"
	manifest.ActiveFileName = "active-1.wal"
	manifest.ActiveFirstSequence = 1
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil {
		t.Fatal(err)
	}

	first, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir,
		"active-1", "active-1.wal", "active-2", "active-2.wal")
	if err != nil {
		t.Fatalf("first rotation: %v", err)
	}
	secondData := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 3, Payload: []byte("three")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 4, Payload: []byte("four")},
	)
	if err := os.WriteFile(filepath.Join(dir, "active-2.wal"), secondData, 0600); err != nil {
		t.Fatal(err)
	}
	second, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir,
		"active-2", "active-2.wal", "active-3", "active-3.wal")
	if err != nil {
		t.Fatalf("second rotation: %v", err)
	}

	if second.Generation != first.Generation+1 || second.Generation != 3 {
		t.Fatalf("unexpected generation progression: first=%d second=%d", first.Generation, second.Generation)
	}
	if len(second.Segments) != 2 {
		t.Fatalf("expected two sealed segments, got %d", len(second.Segments))
	}
	want := [][2]uint64{{1, 2}, {3, 4}}
	for i, segment := range second.Segments {
		if segment.FirstSequence != want[i][0] || segment.LastSequence != want[i][1] {
			t.Fatalf("segment %d has range [%d,%d], want [%d,%d]", i, segment.FirstSequence, segment.LastSequence, want[i][0], want[i][1])
		}
		if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, segment); err != nil {
			t.Fatalf("verify segment %d: %v", i, err)
		}
		data, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(dir, segment)
		if err != nil {
			t.Fatalf("read segment %d: %v", i, err)
		}
		frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
		if err != nil || consumed != len(data) || uint64(len(frames)) != segment.FrameCount {
			t.Fatalf("segment %d frame stream invalid: frames=%d consumed=%d err=%v", i, len(frames), consumed, err)
		}
	}
	if second.ActiveSegmentID != "active-3" || second.ActiveFirstSequence != 5 || second.ActiveFileName != "active-3.wal" {
		t.Fatalf("unexpected final active segment: %+v", second)
	}

	reopened, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := reopened.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !EqualWALManifestBytes(second, persisted) {
		t.Fatalf("reopened manifest differs from second rotation: got=%+v want=%+v", persisted, second)
	}
	intent, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if intent.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 || intent.SourceGeneration != 2 || intent.TargetGeneration != 3 {
		t.Fatalf("final intent does not describe second committed rotation: %+v", intent)
	}
}

 
func TestRotateFileWALV1RejectsActiveReaderLease(t *testing.T) {
 ctx:=context.Background()
 dir:=t.TempDir()
 store,err:=OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"wal.manifest.json"))
 if err!=nil{t.Fatal(err)}
 manifest,err:=store.Load(ctx)
 if err!=nil{t.Fatal(err)}
 data:=encodeWALRecoveryFramesForTest(t,ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1,Payload:[]byte("one")})
 if err:=os.WriteFile(filepath.Join(dir,"active-1.wal"),data,0600);err!=nil{t.Fatal(err)}
 manifest.Generation++;manifest.ActiveSegmentID="active-1";manifest.ActiveFileName="active-1.wal";manifest.ActiveFirstSequence=1
 if err:=store.CompareAndSwap(ctx,0,manifest);err!=nil{t.Fatal(err)}
 lease,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
 if err!=nil{t.Fatal(err)}
 defer lease.Release()
 if _,err:=RotateFileResourceRecoveryTaskConsumerWALV1(ctx,store,dir,"active-1","active-1.wal","active-2","active-2.wal");!errors.Is(err,ErrResourceRecoveryTaskConsumerWALActiveReadersV1){t.Fatalf("rotation did not reject reader: %v",err)}
 persisted,err:=store.Load(ctx)
 if err!=nil{t.Fatal(err)}
 if persisted.Generation!=manifest.Generation||persisted.ActiveSegmentID!="active-1"{t.Fatalf("rotation changed manifest: %+v",persisted)}
}


func TestWALWriterV1AppendsAcrossManifestRotationsAndRestarts(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "wal.manifest.json")
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }

	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-1", "active-1.wal"); err != nil {
		t.Fatal(err)
	}
	manifest.Generation++
	manifest.ActiveSegmentID = "active-1"
	manifest.ActiveFileName = "active-1.wal"
	manifest.ActiveFirstSequence = 1
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }

	writer, err := OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(
		filepath.Join(dir, manifest.ActiveFileName), manifest.ActiveFirstSequence-1,
	)
	if err != nil { t.Fatal(err) }
	for i, payload := range []string{"one", "two"} {
		sequence, appendErr := writer.Append([]byte(payload))
		if appendErr != nil || sequence != uint64(i+1) {
			t.Fatalf("first segment append %d: sequence=%d err=%v", i, sequence, appendErr)
		}
	}
	if err := writer.Close(); err != nil { t.Fatal(err) }

	first, err := RotateFileResourceRecoveryTaskConsumerWALV1(
		ctx, store, dir, "active-1", "active-1.wal", "active-2", "active-2.wal",
	)
	if err != nil { t.Fatalf("first writer rotation: %v", err) }
	if first.ActiveFirstSequence != 3 { t.Fatalf("first rotation active sequence=%d, want 3", first.ActiveFirstSequence) }

	// Simulate process restart: reopen the manifest and initialize the new
	// writer from the manifest's sequence boundary rather than restarting at 1.
	store, err = OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	writer, err = OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(
		filepath.Join(dir, first.ActiveFileName), first.ActiveFirstSequence-1,
	)
	if err != nil { t.Fatal(err) }
	for i, payload := range []string{"three", "four"} {
		sequence, appendErr := writer.Append([]byte(payload))
		if appendErr != nil || sequence != uint64(i+3) {
			t.Fatalf("second segment append %d: sequence=%d err=%v", i, sequence, appendErr)
		}
	}
	if err := writer.Close(); err != nil { t.Fatal(err) }

	second, err := RotateFileResourceRecoveryTaskConsumerWALV1(
		ctx, store, dir, "active-2", "active-2.wal", "active-3", "active-3.wal",
	)
	if err != nil { t.Fatalf("second writer rotation: %v", err) }
	if second.ActiveFirstSequence != 5 || len(second.Segments) != 2 {
		t.Fatalf("unexpected second rotation manifest: %+v", second)
	}

	writer, err = OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(
		filepath.Join(dir, second.ActiveFileName), second.ActiveFirstSequence-1,
	)
	if err != nil { t.Fatal(err) }
	sequence, err := writer.Append([]byte("five"))
	if err != nil || sequence != 5 { t.Fatalf("post-restart append sequence=%d err=%v, want 5", sequence, err) }
	if err := writer.Close(); err != nil { t.Fatal(err) }

	reopened, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(manifestPath)
	if err != nil { t.Fatal(err) }
	persisted, err := reopened.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(second, persisted) { t.Fatalf("manifest changed during active append: %+v", persisted) }
	for i, want := range [][2]uint64{{1, 2}, {3, 4}} {
		segment := persisted.Segments[i]
		if segment.FirstSequence != want[0] || segment.LastSequence != want[1] {
			t.Fatalf("sealed segment %d range=[%d,%d], want %v", i, segment.FirstSequence, segment.LastSequence, want)
		}
		if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, segment); err != nil {
			t.Fatalf("verify segment %d: %v", i, err)
		}
	}
	activeBytes, err := os.ReadFile(filepath.Join(dir, persisted.ActiveFileName))
	if err != nil { t.Fatal(err) }
	activeFrames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(activeBytes)
	if err != nil || consumed != len(activeBytes) || len(activeFrames) != 1 || activeFrames[0].Sequence != 5 {
		t.Fatalf("active WAL does not continue sequence 5: frames=%+v consumed=%d err=%v", activeFrames, consumed, err)
	}
}

func TestRotateFileWALV1BlocksWhilePriorCleanupTombstoneIsPending(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	_, err = RotateFileResourceRecoveryTaskConsumerWALV1(
		ctx, store, dir,
		manifest.ActiveSegmentID, manifest.ActiveFileName,
		"active-next", "active-next.wal",
	)
	if err == nil { t.Fatal("rotation overtook a pending ownership cleanup tombstone") }
	after, loadErr := store.Load(ctx)
	if loadErr != nil { t.Fatal(loadErr) }
	if !EqualWALManifestBytes(after, manifest) { t.Fatal("blocked rotation changed the authoritative Manifest") }
	if _, statErr := os.Lstat(ownerPath); statErr != nil { t.Fatalf("blocked rotation removed the prior ownership sidecar: %v", statErr) }
	if _, loadErr := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); loadErr != nil {
		t.Fatalf("blocked rotation removed pending cleanup tombstone: %v", loadErr)
	}
}

func TestRotateFileWALV1RetiresIntentBeforeCompletedCleanupTombstone(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Reproduce a crash/retry window where cleanup authority is durable but
	// the committed intent unlink failed and therefore the intent remains.
	unlinkErr := errors.New("injected committed intent unlink failure")
	ops := defaultWALRotationIntentFileOpsV1()
	ops.remove = func(string) error { return unlinkErr }
	if err := clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, store, ops); !errors.Is(err, unlinkErr) {
		t.Fatalf("expected injected intent unlink failure, got %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("committed intent should remain after failed unlink: %v", err)
	}

	// Complete sidecar cleanup independently. The old intent must still be
	// retired while its matching SidecarRemoved tombstone is available.
	if err := RunFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, store); err != nil {
		t.Fatal(err)
	}
	cleanup, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil || cleanup.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("cleanup did not reach SidecarRemoved: record=%+v err=%v", cleanup, err)
	}

	activeBytes := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: manifest.ActiveFirstSequence, Payload: []byte("next-generation")},
	)
	if err := os.WriteFile(filepath.Join(dir, manifest.ActiveFileName), activeBytes, 0600); err != nil {
		t.Fatal(err)
	}
	next, err := RotateFileResourceRecoveryTaskConsumerWALV1(
		ctx, store, dir,
		manifest.ActiveSegmentID, manifest.ActiveFileName,
		"active-after-retry", "active-after-retry.wal",
	)
	if err != nil {
		t.Fatalf("rotation did not recover from completed cleanup with surviving intent: %v", err)
	}
	if next.Generation != manifest.Generation+1 || next.ActiveSegmentID != "active-after-retry" {
		t.Fatalf("unexpected post-recovery rotation Manifest: %+v", next)
	}
	if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old cleanup tombstone was not retired: %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("new rotation intent missing after successful rotation: %v", err)
	}
	_ = intent
}

func TestRotateFileWALV1RefusesRetentionFence(t *testing.T) {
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
	activeData := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("active")})
	activePath := filepath.Join(dir, manifest.ActiveFileName)
	if err := os.WriteFile(activePath, activeData, 0600); err != nil { t.Fatal(err) }

	retentionFence, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(filepath.Join(dir, ".wal-retention.lock"))
	if err != nil { t.Fatal(err) }
	defer func() { if err := retentionFence.release(); err != nil { t.Errorf("release test retention fence: %v", err) } }()

	if _, err := RotateFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir,
		manifest.ActiveSegmentID, manifest.ActiveFileName, "active-2", "active-2.wal"); err == nil {
		t.Fatal("rotation proceeded while retention owned the shared lifecycle fence")
	} else if !strings.Contains(err.Error(), "WAL retention is in progress") {
		t.Fatalf("rotation returned unexpected retention-fence error: %v", err)
	}
	persisted, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if persisted.Generation != manifest.Generation || persisted.ActiveSegmentID != manifest.ActiveSegmentID || len(persisted.Segments) != 0 {
		t.Fatalf("retention-fence rejection changed authoritative Manifest: %+v", persisted)
	}
	if _, err := os.Stat(activePath); err != nil {
		t.Fatalf("retention-fence rejection disturbed active WAL file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "active-2.wal")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rotation created replacement active file despite retention fence: %v", err)
	}
}
