package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectFileWALV1ReportsOrphansAndLockArtifactsWithoutMutation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }

	sealedData := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("one")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 2, Payload: []byte("two")},
	)
	sealed, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "sealed-1", "sealed-1.wal", sealedData)
	if err != nil { t.Fatal(err) }
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-2", "active-2.wal"); err != nil { t.Fatal(err) }
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{sealed}
	manifest.ActiveSegmentID = "active-2"
	manifest.ActiveFileName = "active-2.wal"
	manifest.ActiveFirstSequence = 3
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }

	orphanData := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 99, Payload: []byte("orphan")})
	if err := os.WriteFile(filepath.Join(dir, "orphan-99.wal"), orphanData, 0600); err != nil { t.Fatal(err) }
	for _, lockName := range []string{".wal-rotation.lock", "active-2.wal.lock"} {
		if err := os.WriteFile(filepath.Join(dir, lockName), []byte("stale"), 0600); err != nil { t.Fatal(err) }
	}

	report, err := InspectFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if len(report.VerifiedSealedSegmentIDs) != 1 || report.VerifiedSealedSegmentIDs[0] != "sealed-1" {
		t.Fatalf("sealed segment was not verified: %+v", report.VerifiedSealedSegmentIDs)
	}
	if !report.ActiveFilePresent || !report.ActiveFileValid {
		t.Fatalf("active file was not validated: present=%v valid=%v issues=%v", report.ActiveFilePresent, report.ActiveFileValid, report.Issues)
	}
	if len(report.OrphanWALFiles) != 1 || report.OrphanWALFiles[0] != "orphan-99.wal" {
		t.Fatalf("unexpected orphan inventory: %+v", report.OrphanWALFiles)
	}
	if len(report.OrphanDetails) != 1 {
		t.Fatalf("expected orphan inspection details, got %+v", report.OrphanDetails)
	}
	orphan := report.OrphanDetails[0]
	if !orphan.RegularFile || !orphan.Decodable || !orphan.Complete || !orphan.Contiguous ||
		orphan.FirstSequence != 99 || orphan.LastSequence != 99 || orphan.FrameCount != 1 {
		t.Fatalf("valid orphan was not accurately classified: %+v", orphan)
	}
	if report.RotationIntentPresent { t.Fatal("unexpected rotation intent reported") }
	if len(report.LockArtifacts) != 2 {
		t.Fatalf("expected both lock artifacts, got %+v", report.LockArtifacts)
	}
	if len(report.Issues) != 0 { t.Fatalf("unexpected reconciliation issues: %+v", report.Issues) }

	// Inspection is intentionally read-only. It must not reclaim either lock
	// or remove a file merely because it is not referenced by the manifest.
	for _, name := range []string{".wal-rotation.lock", "active-2.wal.lock", "orphan-99.wal"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil { t.Fatalf("inspection mutated %s: %v", name, err) }
	}
}

func TestInspectFileWALV1ReportsMissingAndCorruptCommittedFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	sealedData := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("sealed")})
	sealed, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "sealed-1", "sealed-1.wal", sealedData)
	if err != nil { t.Fatal(err) }
	manifest, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	manifest.Generation++
	manifest.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{sealed}
	manifest.ActiveSegmentID = "active-2"
	manifest.ActiveFileName = "active-2.wal"
	manifest.ActiveFirstSequence = 2
	if err := store.CompareAndSwap(ctx, 0, manifest); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "active-2.wal"), []byte("truncated"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "sealed-1.wal"), []byte("tampered"), 0600); err != nil { t.Fatal(err) }

	report, err := InspectFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if report.ActiveFileValid { t.Fatal("corrupt active file reported valid") }
	if len(report.VerifiedSealedSegmentIDs) != 0 { t.Fatalf("tampered sealed segment reported verified: %+v", report.VerifiedSealedSegmentIDs) }
	if len(report.Issues) < 2 { t.Fatalf("expected active and sealed integrity issues, got %+v", report.Issues) }
}

 
func TestInspectFileWALV1UsesAndReleasesReaderLease(t *testing.T) {
 ctx:=context.Background()
 dir:=t.TempDir()
 store,err:=OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"wal.manifest.json"))
 if err!=nil{t.Fatal(err)}
 if _,err:=InspectFileResourceRecoveryTaskConsumerWALV1(ctx,store,dir);err!=nil{t.Fatal(err)}
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil{t.Fatal(err)}
 count,countErr:=gate.ReaderCount()
 releaseErr:=gate.Release()
 if countErr!=nil{t.Fatal(countErr)}
 if releaseErr!=nil{t.Fatal(releaseErr)}
 if count!=0{t.Fatalf("inspection leaked %d reader leases",count)}
 if err:=os.WriteFile(filepath.Join(dir,resourceRecoveryTaskConsumerWALRetentionFenceNameV1),[]byte("held"),0600);err!=nil{t.Fatal(err)}
 if _,err:=InspectFileResourceRecoveryTaskConsumerWALV1(ctx,store,dir);!errors.Is(err,ErrResourceRecoveryTaskConsumerWALRetentionInProgressV1){t.Fatalf("inspection ignored retention fence: %v",err)}
}


func TestInspectFileWALV1ClassifiesUnsafeAndIncompleteOrphanCandidates(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }

	valid := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 7, Payload: []byte("seven")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 8, Payload: []byte("eight")},
	)
	if err := os.WriteFile(filepath.Join(dir, "orphan-valid.wal"), valid, 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "orphan-truncated.wal"), valid[:len(valid)-1], 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "orphan-corrupt.wal"), []byte("not a WAL frame"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, ".wal-rotation.intent.json.tmp-recovery"), []byte("partial"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "wal.manifest.json.tmp-abandoned"), []byte("partial"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(filepath.Join(dir, "orphan-valid.wal"), filepath.Join(dir, "orphan-link.wal")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	report, err := InspectFileResourceRecoveryTaskConsumerWALV1(ctx, store, dir)
	if err != nil { t.Fatal(err) }
	if len(report.OrphanDetails) != 4 { t.Fatalf("expected four orphan classifications, got %+v", report.OrphanDetails) }
	byName := make(map[string]ResourceRecoveryTaskConsumerWALOrphanInspectionV1)
	for _, item := range report.OrphanDetails { byName[item.Name] = item }
	good := byName["orphan-valid.wal"]
	if !good.RegularFile || !good.Decodable || !good.Complete || !good.Contiguous || good.FrameCount != 2 {
		t.Fatalf("valid orphan classification incorrect: %+v", good)
	}
	truncated := byName["orphan-truncated.wal"]
	if !truncated.RegularFile || !truncated.Decodable || truncated.Complete || truncated.Issue == "" {
		t.Fatalf("truncated orphan classification incorrect: %+v", truncated)
	}
	corrupt := byName["orphan-corrupt.wal"]
	if !corrupt.RegularFile || corrupt.Decodable || corrupt.Issue == "" {
		t.Fatalf("corrupt orphan classification incorrect: %+v", corrupt)
	}
	link := byName["orphan-link.wal"]
	if link.RegularFile || link.Issue == "" {
		t.Fatalf("symlink orphan was not rejected: %+v", link)
	}
	if len(report.TemporaryArtifacts) != 2 {
		t.Fatalf("expected both abandoned temp artifacts, got %+v", report.TemporaryArtifacts)
	}
	// Classification is read-only: no candidate or temporary artifact is reclaimed.
	for _, name := range []string{"orphan-valid.wal", "orphan-truncated.wal", "orphan-corrupt.wal", "orphan-link.wal", ".wal-rotation.intent.json.tmp-recovery", "wal.manifest.json.tmp-abandoned"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil { t.Fatalf("inspection removed candidate %s: %v", name, err) }
	}
}
