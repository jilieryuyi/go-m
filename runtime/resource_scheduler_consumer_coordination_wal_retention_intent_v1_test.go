package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"path/filepath"
 "strings"
	"testing"
	"time"
)

func validWALRetentionIntentForTestV1() ResourceRecoveryTaskConsumerWALRetentionIntentV1 {
	now := time.Now().UTC()
	return ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version: resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID: "retention-001",
		Phase: ResourceRecoveryTaskConsumerWALRetentionPreparedV1,
		StreamID: "stream-001",
		SourceManifestGeneration: 7,
		TargetManifestGeneration: 8,
		CheckpointThroughSequence: 6,
		CheckpointRevision: 11,
		SnapshotRevision: 13,
		ProofHash: [32]byte{1},
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{
			{ID:"segment-001", FileName:"segment-001.wal", FirstSequence:1, LastSequence:2, FrameCount:2, ByteSize:128, SHA256:[32]byte{2}, SealedAt:now},
			{ID:"segment-002", FileName:"segment-002.wal", FirstSequence:3, LastSequence:4, FrameCount:2, ByteSize:128, SHA256:[32]byte{3}, SealedAt:now},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func TestWALRetentionIntentTempCleanupRequiresOwnedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".wal-retention.intent-temp")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	ownedInfo, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	originalPath := path + ".original"
	replacement := []byte("replacement")
	replaceBeforeRename := func(source, destination string) error {
		if err := os.Rename(source, originalPath); err != nil {
			return err
		}
		if err := os.WriteFile(source, replacement, 0600); err != nil {
			return err
		}
		return os.Rename(source, destination)
	}
	err = removeWALRetentionIntentTempIfOwnedWithRenameV1(path, ownedInfo, replaceBeforeRename)
	if err == nil || !strings.Contains(err.Error(), "path was replaced") {
		t.Fatalf("cleanup did not detect replacement between ownership check and quarantine rename: %v", err)
	}
	const preservedMarker = "unexpected file preserved at "
	index := strings.LastIndex(err.Error(), preservedMarker)
	if index < 0 {
		t.Fatalf("replacement preservation path missing from error: %v", err)
	}
	preservedPath := strings.TrimSpace(err.Error()[index+len(preservedMarker):])
	got, err := os.ReadFile(preservedPath)
	if err != nil {
		t.Fatalf("replacement file was not preserved in quarantine: %v", err)
	}
	if string(got) != string(replacement) {
		t.Fatalf("replacement file was modified: %q", got)
	}
	if got, err := os.ReadFile(originalPath); err != nil || string(got) != "original" {
		t.Fatalf("original owned file was not preserved: data=%q err=%v", got, err)
	}
	if err := removeWALRetentionIntentTempIfOwnedV1(path, nil); err == nil {
		t.Fatal("cleanup accepted a missing ownership identity")
	}
}
func TestWALRetentionIntentV1RejectsSymlinkIntentFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "intent.json")
	encoded, err := json.Marshal(validWALRetentionIntentForTestV1())
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(target, encoded, 0600); err != nil { t.Fatal(err) }
	link := filepath.Join(dir, ".wal-retention.intent.json")
	if err := os.Symlink(target, link); err != nil { t.Skipf("symlink unavailable: %v", err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(context.Background(), dir); err == nil {
		t.Fatal("symlinked retention intent file was accepted")
	}
	next := validWALRetentionIntentForTestV1()
	next.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1
	next.UpdatedAt = next.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(context.Background(), dir, next); err == nil {
		t.Fatal("save followed symlinked retention intent file")
	}
	got, err := os.ReadFile(target)
	if err != nil { t.Fatal(err) }
	if string(got) != string(encoded) { t.Fatal("symlink target was modified") }
}

func TestWALRetentionIntentV1RejectsOversizedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".wal-retention.intent.json")
	if err := os.WriteFile(path, make([]byte, maxResourceRecoveryTaskConsumerWALRetentionIntentBytesV1+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(context.Background(), dir); err == nil {
		t.Fatal("oversized retention intent was accepted")
	}
}

func TestWALRetentionFenceV1RejectsSymlinkDirectory(t *testing.T) {
	parent := t.TempDir()
	target := t.TempDir()
	link := filepath.Join(parent, "wal")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(link); err == nil {
		t.Fatal("retention fence was acquired through a symlinked directory")
	}
	if _, err := os.Lstat(filepath.Join(target, ".wal-retention.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retention fence was created in symlink target: %v", err)
	}
}

func TestWALRetentionFenceV1RejectsNonDirectoryPath(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "wal")
	if err := os.WriteFile(path, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(path); err == nil {
		t.Fatal("retention fence was acquired with a regular file as its directory")
	}
}

func TestWALRetentionIntentV1DurablePhaseProgression(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := validWALRetentionIntentForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if got.RetentionID != intent.RetentionID || got.Phase != ResourceRecoveryTaskConsumerWALRetentionPreparedV1 || len(got.Segments) != 2 {
		t.Fatalf("unexpected persisted intent: %+v", got)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	got, err = LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if got.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 { t.Fatalf("phase not persisted: %s", got.Phase) }
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, intent); err != nil { t.Fatalf("idempotent phase save failed: %v", err) }
}

func TestWALRetentionIntentV1RejectsUnsafeTransitions(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	initial := validWALRetentionIntentForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, initial); err != nil { t.Fatal(err) }

	skipped := initial
	skipped.Phase = ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1
	skipped.UpdatedAt = initial.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, skipped); err == nil {
		t.Fatal("retention intent skipped ManifestPublished phase")
	}

	changed := initial
	changed.ProofHash[0] ^= 0xff
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, changed); err == nil {
		t.Fatal("retention intent proof identity was mutable")
	}

	regressed := initial
	regressed.Phase = ResourceRecoveryTaskConsumerWALRetentionPreparedV1
	regressed.UpdatedAt = initial.CreatedAt.Add(time.Second)
	published := initial
	published.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1
	published.UpdatedAt = initial.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, published); err != nil { t.Fatal(err) }
	staleTimestamp := published
	staleTimestamp.UpdatedAt = published.CreatedAt.Add(time.Millisecond)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, staleTimestamp); err == nil {
		t.Fatal("retention intent update timestamp moved backwards")
	}
	regressed.UpdatedAt = published.UpdatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, regressed); err == nil {
		t.Fatal("retention intent phase regressed")
	}
}

func TestWALRetentionIntentV1RejectsNonPrefixEvidence(t *testing.T) {
	intent := validWALRetentionIntentForTestV1()
	intent.Segments[1].FirstSequence = 4
	intent.Segments[1].LastSequence = 5
	intent.Segments[1].FrameCount = 2
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err == nil {
		t.Fatal("retention intent accepted a sequence gap in selected prefix")
	}
	intent = validWALRetentionIntentForTestV1()
	intent.CheckpointThroughSequence = 3
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err == nil {
		t.Fatal("retention intent accepted checkpoint that does not cover selected prefix")
	}
	intent = validWALRetentionIntentForTestV1()
	intent.Segments[0].FileName = "../outside.wal"
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err == nil {
		t.Fatal("retention intent accepted a path traversal filename")
	}
}

func TestWALRetentionFenceV1SerializesIndependentCallers(t *testing.T) {
	dir := t.TempDir()
	first, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
	if err != nil { t.Fatal(err) }
	if _, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir); !errors.Is(err, os.ErrExist) {
		t.Fatalf("second retention fence error=%v, want os.ErrExist", err)
	}
	if err := first.release(); err != nil { t.Fatal(err) }
	second, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
	if err != nil { t.Fatalf("fence could not be reacquired after release: %v", err) }
	if err := second.release(); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(dir, ".wal-retention.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retention fence remained after release: %v", err)
	}
}

func TestWALRetentionIntentV1HonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled load error=%v", err)
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, t.TempDir(), validWALRetentionIntentForTestV1()); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled save error=%v", err)
	}
}

func TestWALRetentionIntentV1IdempotentSaveRetriesDirectorySync(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := validWALRetentionIntentForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}

	syncErr := errors.New("injected directory sync failure")
	calls := 0
	err := saveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, intent, func(string) error {
		calls++
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("idempotent retry did not propagate directory sync failure: %v", err)
	}
	if calls != 1 {
		t.Fatalf("directory sync called %d times, want 1", calls)
	}

	calls = 0
	err = saveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, intent, func(string) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("idempotent retry after sync failure: %v", err)
	}
	if calls != 1 {
		t.Fatalf("successful retry synchronized directory %d times, want 1", calls)
	}
}

 
func TestWALRetentionIntentV1ManifestDigestPairValidation(t *testing.T) {
	intent := validWALRetentionIntentForTestV1()
	// Zero digests remain accepted for pre-digest V1 intents already persisted
	// by earlier releases.
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
		t.Fatalf("legacy V1 intent without manifest digests rejected: %v", err)
	}
	intent.SourceManifestHash = [32]byte{1}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err == nil {
		t.Fatal("intent accepted only one of source/target manifest digests")
	}
	intent.TargetManifestHash = [32]byte{2}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
		t.Fatalf("intent with paired manifest digests rejected: %v", err)
	}
	intent.TargetManifestHash = intent.SourceManifestHash
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err == nil {
		t.Fatal("intent accepted identical source and target manifest digests for consecutive generations")
	}
}


func TestWALRetentionIntentV1AnchorIsPartOfImmutableIdentity(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := validWALRetentionIntentForTestV1()
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: intent.StreamID, ThroughSequence: intent.CheckpointThroughSequence,
		WALPrefixHash: [32]byte{8}, CheckpointRevision: intent.CheckpointRevision,
		SnapshotRevision: intent.SnapshotRevision, ManifestGeneration: intent.TargetManifestGeneration,
		CreatedAt: intent.CreatedAt,
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	intent.WALPrefixHash = anchor.WALPrefixHash
	intent.Anchor = anchor
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, intent); err != nil {
		t.Fatalf("save anchored intent: %v", err)
	}
	tampered := intent
	tampered.Anchor.WALPrefixHash = [32]byte{9}
	tampered.Anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(tampered.Anchor)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, tampered); err == nil {
		t.Fatal("retention intent accepted a different anchor under the same transaction identity")
	}
	got, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if got.Anchor != anchor {
		t.Fatalf("persisted immutable anchor changed: got %+v want %+v", got.Anchor, anchor)
	}
}


func TestWALRetentionIntentTempCleanupQuarantinesReplacementV1(t *testing.T) {
 dir:=t.TempDir()
 path:=filepath.Join(dir,"intent.tmp")
 if err:=os.WriteFile(path,[]byte("owned"),0600);err!=nil{t.Fatal(err)}
 owned,err:=os.Lstat(path);if err!=nil{t.Fatal(err)}
 replacement:=[]byte("replacement")
 injected:=errors.New("injected rename boundary")
 err=removeWALRetentionIntentTempIfOwnedWithRenameV1(path,owned,func(source,destination string)error{
  backup:=source+".owned"
  if err:=os.Rename(source,backup);err!=nil{return err}
  if err:=os.WriteFile(source,replacement,0600);err!=nil{return err}
  return os.Rename(source,destination)
 })
 if err==nil || errors.Is(err,injected){t.Fatalf("replacement race was not rejected: %v",err)}
 if _,err:=os.Lstat(path);!errors.Is(err,os.ErrNotExist){t.Fatalf("replacement remained at original path, want quarantined: %v",err)}
 entries,err:=os.ReadDir(dir);if err!=nil{t.Fatal(err)}
 found:=false
 for _,entry:=range entries{
  if !entry.IsDir() || !strings.HasPrefix(entry.Name(),".wal-retention-intent-quarantine-"){continue}
  data,readErr:=os.ReadFile(filepath.Join(dir,entry.Name(),"intent.tmp"))
  if readErr==nil && string(data)==string(replacement){found=true}
 }
 if !found{t.Fatal("replacement was not preserved in private quarantine")}
}

func TestWALRetentionIntentEncodedSizeLimitV1(t *testing.T) {
	limit := int(maxResourceRecoveryTaskConsumerWALRetentionIntentBytesV1)
	if err := validateWALRetentionIntentEncodedSizeV1(make([]byte, limit)); err != nil {
		t.Fatalf("payload at exact limit rejected: %v", err)
	}
	if err := validateWALRetentionIntentEncodedSizeV1(make([]byte, limit+1)); err == nil {
		t.Fatal("payload above read limit accepted for persistence")
	}
}

func TestWALRetentionIntentV1RequiresPreparedInitialPhase(t *testing.T) {
	for _, phase := range []ResourceRecoveryTaskConsumerWALRetentionPhaseV1{
		ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1,
		ResourceRecoveryTaskConsumerWALRetentionCommittedV1,
	} {
		t.Run(string(phase), func(t *testing.T) {
			dir := t.TempDir()
			intent := validWALRetentionIntentForTestV1()
			intent.Phase = phase
			if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(context.Background(), dir, intent); err == nil {
				t.Fatalf("initial phase %q was accepted without a prepared record", phase)
			}
			if _, err := os.Lstat(filepath.Join(dir, ".wal-retention.intent.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid initial phase created a durable intent: %v", err)
			}
		})
	}
}


func TestWALRetentionIntentV1RetriesPublishedPhaseAfterDirectorySyncFailure(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	prepared := validWALRetentionIntentForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, prepared); err != nil {
		t.Fatal(err)
	}

	published := prepared
	published.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1
	published.UpdatedAt = prepared.UpdatedAt.Add(time.Second)
	syncErr := errors.New("injected phase directory sync failure")
	calls := 0
	err := saveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, published, func(string) error {
		calls++
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("phase publication error=%v, want directory sync failure", err)
	}
	if calls != 1 {
		t.Fatalf("directory sync called %d times, want 1", calls)
	}

	visible, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil {
		t.Fatalf("load atomically installed phase after uncertain sync: %v", err)
	}
	if visible.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 {
		t.Fatalf("visible phase=%q, want manifest_published", visible.Phase)
	}

	calls = 0
	err = saveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir, published, func(string) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("idempotent retry did not confirm directory durability: %v", err)
	}
	if calls != 1 {
		t.Fatalf("retry directory sync called %d times, want 1", calls)
	}
	confirmed, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(confirmed, published) {
		t.Fatalf("retry changed durable phase: got %+v want %+v", confirmed, published)
	}
}


func TestWALRetentionIntentV1RejectsAnchorPrefixDigestMismatch(t *testing.T) {
	intent := validWALRetentionIntentForTestV1()
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: intent.StreamID,
		ThroughSequence: intent.CheckpointThroughSequence,
		WALPrefixHash: [32]byte{8},
		CheckpointRevision: intent.CheckpointRevision,
		SnapshotRevision: intent.SnapshotRevision,
		ManifestGeneration: intent.TargetManifestGeneration,
		CreatedAt: intent.CreatedAt,
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	intent.Anchor = anchor
	intent.WALPrefixHash = [32]byte{9}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err == nil || !strings.Contains(err.Error(), "prefix digest") {
		t.Fatalf("intent with mismatched Anchor prefix digest error=%v, want prefix digest mismatch", err)
	}
	// Old V1 intents did not persist the explicit field; their embedded,
	// self-validating Anchor remains readable for compatibility.
	intent.WALPrefixHash = [32]byte{}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
		t.Fatalf("legacy anchored intent rejected: %v", err)
	}
	intent.WALPrefixHash = anchor.WALPrefixHash
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
		t.Fatalf("intent with matching Anchor prefix digest rejected: %v", err)
	}
}


func TestWALRetentionIntentTempCleanupPreservesSubstitutedQuarantineOnRenameFailureV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "intent.tmp")
	if err := os.WriteFile(path, []byte("owned"), 0600); err != nil {
		t.Fatal(err)
	}
	owned, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	renameErr := errors.New("injected intent quarantine rename failure")
	var quarantinePath string
	renameFile := func(source, destination string) error {
		quarantinePath = filepath.Dir(destination)
		// The freshly-created quarantine directory is empty. Remove it and
		// substitute a regular file at the same pathname, avoiding symlink
		// privileges and directory-rename semantics on Windows.
		if err := os.Remove(quarantinePath); err != nil {
			return err
		}
		if err := os.WriteFile(quarantinePath, []byte("substituted quarantine"), 0600); err != nil {
			return err
		}
		return renameErr
	}

	err = removeWALRetentionIntentTempIfOwnedWithRenameV1(path, owned, renameFile)
	if !errors.Is(err, renameErr) {
		t.Fatalf("cleanup error = %v, want injected rename error", err)
	}
	info, err := os.Lstat(quarantinePath)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("substituted quarantine file was not preserved: info=%v err=%v", info, err)
	}
	if data, err := os.ReadFile(quarantinePath); err != nil || string(data) != "substituted quarantine" {
		t.Fatalf("substituted quarantine contents changed: data=%q err=%v", data, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "owned" {
		t.Fatalf("source temp file changed: data=%q err=%v", data, err)
	}
}

func TestWALRetentionIntentTempCleanupPreservesSubstitutedQuarantineAfterRemovalV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "intent.tmp")
	if err := os.WriteFile(path, []byte("owned"), 0600); err != nil {
		t.Fatal(err)
	}
	owned, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	var quarantineDir, preservedPath string
	renameFile := func(source, destination string) error {
		if err := os.Rename(source, destination); err != nil {
			return err
		}
		quarantineDir = filepath.Dir(destination)
		// Move the quarantined owned file out, then replace its now-empty
		// parent pathname. This models substitution without renaming a
		// directory (which is not portable across Windows configurations).
		preservedPath = quarantineDir + ".preserved"
		if err := os.Rename(destination, preservedPath); err != nil {
			return err
		}
		if err := os.Remove(quarantineDir); err != nil {
			return err
		}
		return os.Mkdir(quarantineDir, 0700)
	}

	if err := removeWALRetentionIntentTempIfOwnedWithRenameV1(path, owned, renameFile); err == nil || !strings.Contains(err.Error(), "inspect quarantined") {
		t.Fatalf("cleanup after quarantine path substitution = %v, want refusal", err)
	}
	info, err := os.Lstat(quarantineDir)
	if err != nil || !info.IsDir() {
		t.Fatalf("substituted quarantine directory was not preserved: info=%v err=%v", info, err)
	}
	entries, err := os.ReadDir(quarantineDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("substituted quarantine directory was modified: %v", entries)
	}
	data, err := os.ReadFile(preservedPath)
	if err != nil || string(data) != "owned" {
		t.Fatalf("original quarantined file was not preserved: data=%q err=%v", data, err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source temp path still exists after successful quarantine: %v", err)
	}
}

