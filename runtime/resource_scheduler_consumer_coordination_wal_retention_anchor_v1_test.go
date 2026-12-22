package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func retentionProofForAnchorTestV1() ResourceRecoveryTaskConsumerWALRetentionProofV1 {
	return ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID:"stream",ThroughSequence:10,VerifiedFrames:10,
		WALPrefixHash:[32]byte{1},CheckpointRevision:5,SnapshotRevision:8,ProofHash:[32]byte{2},
	}
}

func TestWALRetentionAnchorV1PersistsAndAdvancesChain(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	now := time.Now().UTC()
	first, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(retentionProofForAnchorTestV1(), 4, nil, now)
	if err != nil { t.Fatal(err) }
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx,dir,first); err != nil { t.Fatal(err) }
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx,dir)
	if err != nil { t.Fatal(err) }
	if loaded != first { t.Fatalf("loaded anchor mismatch: %+v",loaded) }

	secondProof := retentionProofForAnchorTestV1()
	secondProof.ThroughSequence = 20
	secondProof.WALPrefixHash = [32]byte{3}
	secondProof.CheckpointRevision = 7
	secondProof.SnapshotRevision = 9
	secondProof.ProofHash = [32]byte{4}
	second, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(secondProof, 6, &first, now.Add(time.Second))
	if err != nil { t.Fatal(err) }
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx,dir,second); err != nil { t.Fatal(err) }
	loaded, err = LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx,dir)
	if err != nil { t.Fatal(err) }
	if loaded != second { t.Fatalf("advanced anchor mismatch: %+v",loaded) }
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx,dir,second); err != nil { t.Fatalf("idempotent save: %v",err) }
}

func TestWALRetentionAnchorV1RejectsTamperAndBrokenChain(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	first, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(retentionProofForAnchorTestV1(),4,nil,time.Now().UTC())
	if err != nil { t.Fatal(err) }
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx,dir,first); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(filepath.Join(dir,".wal-retention.anchor.json"))
	if err != nil { t.Fatal(err) }
	data[len(data)/2] ^= 1
	if err := os.WriteFile(filepath.Join(dir,".wal-retention.anchor.json"),data,0600); err != nil { t.Fatal(err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx,dir); err == nil { t.Fatal("tampered anchor accepted") }

	other := t.TempDir()
	secondProof := retentionProofForAnchorTestV1()
	secondProof.ThroughSequence = 20
	second, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(secondProof,6,&first,time.Now().UTC().Add(time.Second))
	if err != nil { t.Fatal(err) }
	second.PreviousAnchorHash = [32]byte{99}
	second.AnchorHash = canonicalWALRetentionAnchorHashV1(second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx,other,second); err == nil { t.Fatal("anchor with missing predecessor accepted") }
}

func TestWALRetentionAnchorV1RejectsSnapshotRevisionRegression(t *testing.T) {
	first, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		retentionProofForAnchorTestV1(), 4, nil, time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}
	nextProof := retentionProofForAnchorTestV1()
	nextProof.ThroughSequence = 20
	nextProof.WALPrefixHash = [32]byte{3}
	nextProof.CheckpointRevision = 6
	nextProof.SnapshotRevision = 7 // Still covers the checkpoint, but regresses from 8.
	nextProof.ProofHash = [32]byte{4}
	if _, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		nextProof, 6, &first, time.Now().UTC().Add(time.Second),
	); err == nil {
		t.Fatal("anchor with regressing snapshot revision accepted")
	}
}

func TestWALRetentionAnchorV1SaveRejectsRehashedSnapshotRegression(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	now := time.Now().UTC()
	first, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		retentionProofForAnchorTestV1(), 4, nil, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, first); err != nil {
		t.Fatal(err)
	}

	proof := retentionProofForAnchorTestV1()
	proof.ThroughSequence = 20
	proof.WALPrefixHash = [32]byte{3}
	proof.CheckpointRevision = 7
	proof.SnapshotRevision = 9
	proof.ProofHash = [32]byte{4}
	next, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		proof, 6, &first, now.Add(time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a caller constructing a validly hashed anchor without using
	// the constructor. The snapshot still covers its checkpoint, but regresses
	// relative to the persisted predecessor.
	next.SnapshotRevision = 7
	next.AnchorHash = canonicalWALRetentionAnchorHashV1(next)
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(next); err != nil {
		t.Fatalf("fixture must be individually valid: %v", err)
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, next); err == nil {
		t.Fatal("save accepted rehashed anchor with regressing snapshot revision")
	}
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != first {
		t.Fatalf("rejected save changed persisted anchor: got %+v, want %+v", loaded, first)
	}
}

func TestWALRetentionAnchorV1IdempotentSaveRetriesDirectorySync(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		retentionProofForAnchorTestV1(), 4, nil, time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, anchor); err != nil {
		t.Fatal(err)
	}

	syncErr := errors.New("injected directory sync failure")
	calls := 0
	err = saveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, anchor, func(string) error {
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
	err = saveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, anchor, func(string) error {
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


func TestWALRetentionAnchorV1InitialSaveUsesInjectedDirectorySync(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		retentionProofForAnchorTestV1(), 4, nil, time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}

	syncErr := errors.New("injected initial directory sync failure")
	calls := 0
	err = saveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, anchor, func(got string) error {
		calls++
		if got != dir {
			t.Fatalf("sync directory = %q, want %q", got, dir)
		}
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("initial save did not propagate injected sync failure: %v", err)
	}
	if calls != 1 {
		t.Fatalf("directory sync called %d times, want 1", calls)
	}

	// Rename has already installed the anchor. A retry must observe the
	// identical value and re-establish the directory durability barrier.
	calls = 0
	err = saveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, anchor, func(string) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("retry after uncertain initial directory sync: %v", err)
	}
	if calls != 1 {
		t.Fatalf("retry directory sync called %d times, want 1", calls)
	}
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != anchor {
		t.Fatalf("loaded anchor = %+v, want %+v", loaded, anchor)
	}
}


func TestWALRetentionAnchorV1RejectsCreatedAtRegression(t *testing.T) {
	now := time.Now().UTC()
	first, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		retentionProofForAnchorTestV1(), 4, nil, now,
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		at   time.Time
	}{
		{name: "equal", at: now},
		{name: "regressing", at: now.Add(-time.Nanosecond)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proof := retentionProofForAnchorTestV1()
			proof.ThroughSequence = 20
			proof.WALPrefixHash = [32]byte{3}
			proof.CheckpointRevision = 6
			proof.SnapshotRevision = 9
			proof.ProofHash = [32]byte{4}
			if _, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
				proof, 6, &first, tc.at,
			); err == nil {
				t.Fatal("anchor with non-advancing creation time accepted")
			}
		})
	}
}

func TestWALRetentionAnchorV1SaveRejectsRehashedCreatedAtRegression(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	now := time.Now().UTC()
	first, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		retentionProofForAnchorTestV1(), 4, nil, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, first); err != nil {
		t.Fatal(err)
	}

	proof := retentionProofForAnchorTestV1()
	proof.ThroughSequence = 20
	proof.WALPrefixHash = [32]byte{3}
	proof.CheckpointRevision = 7
	proof.SnapshotRevision = 9
	proof.ProofHash = [32]byte{4}
	next, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		proof, 6, &first, now.Add(time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a caller bypassing the constructor and recomputing a valid
	// digest over a timestamp that does not advance the persisted predecessor.
	next.CreatedAt = first.CreatedAt
	next.AnchorHash = canonicalWALRetentionAnchorHashV1(next)
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(next); err != nil {
		t.Fatalf("fixture must be individually valid: %v", err)
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, next); err == nil {
		t.Fatal("save accepted rehashed anchor with non-advancing creation time")
	}
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != first {
		t.Fatalf("rejected save changed persisted anchor: got %+v, want %+v", loaded, first)
	}
}


type injectedWALRetentionAnchorTempFileV1 struct {
	*os.File
	failPoint string
}

func (f *injectedWALRetentionAnchorTempFileV1) Chmod(mode os.FileMode) error {
	if f.failPoint == "chmod" { return errors.New("injected anchor chmod failure") }
	return f.File.Chmod(mode)
}
func (f *injectedWALRetentionAnchorTempFileV1) Write(data []byte) (int, error) {
	if f.failPoint == "write" { return 0, errors.New("injected anchor write failure") }
	return f.File.Write(data)
}
func (f *injectedWALRetentionAnchorTempFileV1) Sync() error {
	if f.failPoint == "file sync" { return errors.New("injected anchor file sync failure") }
	return f.File.Sync()
}
func (f *injectedWALRetentionAnchorTempFileV1) Close() error {
	err := f.File.Close()
	if f.failPoint == "close" { return errors.Join(err, errors.New("injected anchor close failure")) }
	return err
}

func TestWALRetentionAnchorV1RecoversAtomicPublicationFailures(t *testing.T) {
	failurePoints := []string{"create temp", "chmod", "write", "file sync", "close", "rename", "directory sync"}
	for _, failurePoint := range failurePoints {
		t.Run(failurePoint, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			now := time.Now().UTC()
			proof := ResourceRecoveryTaskConsumerWALRetentionProofV1{
				StreamID: "anchor-failure-stream", ThroughSequence: 8,
				WALPrefixHash: [32]byte{0x81}, CheckpointRevision: 5,
				SnapshotRevision: 6, ProofHash: [32]byte{0x82},
			}
			anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, 3, nil, now)
			if err != nil { t.Fatal(err) }

			createTemp := func(directory, pattern string) (walRetentionAnchorTempFileV1, error) {
				if failurePoint == "create temp" { return nil, errors.New("injected anchor temp creation failure") }
				file, err := os.CreateTemp(directory, pattern)
				if err != nil { return nil, err }
				return &injectedWALRetentionAnchorTempFileV1{File: file, failPoint: failurePoint}, nil
			}
			renameFile := func(oldPath, newPath string) error {
				if failurePoint == "rename" && filepath.Base(newPath) == ".wal-retention.anchor.json" {
					return errors.New("injected anchor publication rename failure")
				}
				return os.Rename(oldPath, newPath)
			}
			syncDirectory := func(directory string) error {
				if failurePoint == "directory sync" { return errors.New("injected anchor directory sync failure") }
				return syncResourceRecoveryTaskConsumerWALDirectoryV1(directory)
			}

			err = saveFileResourceRecoveryTaskConsumerWALRetentionAnchorWithOpsV1(
				ctx, dir, anchor, createTemp, renameFile, syncDirectory,
			)
			if err == nil { t.Fatal("injected anchor persistence failure was ignored") }

			anchorPath := filepath.Join(dir, ".wal-retention.anchor.json")
			persisted, loadErr := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
			if failurePoint == "directory sync" {
				if loadErr != nil { t.Fatalf("renamed Anchor must be readable despite uncertain directory durability: %v", loadErr) }
				if persisted != anchor { t.Fatalf("published Anchor differs: got %+v want %+v", persisted, anchor) }
			} else if !errors.Is(loadErr, os.ErrNotExist) {
				t.Fatalf("Anchor appeared before successful atomic rename: anchor=%+v err=%v", persisted, loadErr)
			}
			if failurePoint != "directory sync" {
				entries, readErr := os.ReadDir(dir)
				if readErr != nil { t.Fatal(readErr) }
				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), ".wal-retention.anchor-") {
						t.Fatalf("temporary Anchor file leaked after failure: %q", entry.Name())
					}
				}
			}

			// A restart/retry with normal filesystem operations must either
			// publish the absent Anchor or durably confirm the already-renamed
			// identical Anchor. It must never replace a different chain head.
			if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir, anchor); err != nil {
				t.Fatalf("normal retry after %q failure failed: %v", failurePoint, err)
			}
			retried, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, dir)
			if err != nil { t.Fatal(err) }
			if retried != anchor { t.Fatalf("retry changed Anchor: got %+v want %+v", retried, anchor) }
			if _, err := os.Stat(anchorPath); err != nil { t.Fatalf("durable Anchor missing after retry: %v", err) }
		})
	}
}

func TestWALRetentionAnchorV1BindsFileIdentityAcrossEpochs(t *testing.T) {
	proof := retentionProofForAnchorTestV1()
	proof.WALInstanceID = strings.Repeat("a", 64)
	proof.WALPath = filepath.Join(t.TempDir(), "orders.wal")
	now := time.Now().UTC()
	first, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, 4, nil, now)
	if err != nil { t.Fatal(err) }
	if first.WALInstanceID != proof.WALInstanceID || first.WALPath != proof.WALPath {
		t.Fatalf("anchor did not retain WAL file identity: %+v", first)
	}
	other := first
	other.WALPath = filepath.Join(filepath.Dir(proof.WALPath), "replacement.wal")
	other.AnchorHash = canonicalWALRetentionAnchorHashV1(other)
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(other); err != nil {
		t.Fatalf("individually valid replacement anchor fixture: %v", err)
	}
	if other.AnchorHash == first.AnchorHash { t.Fatal("Anchor digest did not bind WAL file identity") }

	nextProof := proof
	nextProof.ThroughSequence = 20
	nextProof.WALPrefixHash = [32]byte{3}
	nextProof.CheckpointRevision = 7
	nextProof.SnapshotRevision = 9
	nextProof.ProofHash = [32]byte{4}
	nextProof.WALPath = other.WALPath
	if _, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(nextProof, 6, &first, now.Add(time.Second)); err == nil {
		t.Fatal("retention anchor chain accepted a changed WAL file identity")
	}
}


func TestWALRetentionAnchorV1DoesNotPublishOrRemoveReplacedTempFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
		retentionProofForAnchorTestV1(), 4, nil, time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}

	var tempPath string
	lstatCalls := 0
	renameCalls := 0
	replacement := []byte("replacement owned by another process")
	replacementIdentityPath := filepath.Join(dir, "identity-reference")
	if err := os.WriteFile(replacementIdentityPath, []byte("distinct inode"), 0600); err != nil {
		t.Fatal(err)
	}
	replacementInfo, err := os.Lstat(replacementIdentityPath)
	if err != nil {
		t.Fatal(err)
	}
	createTemp := func(directory, pattern string) (walRetentionAnchorTempFileV1, error) {
		file, createErr := os.CreateTemp(directory, pattern)
		if createErr != nil {
			return nil, createErr
		}
		tempPath = file.Name()
		return file, nil
	}
	lstatFile := func(path string) (os.FileInfo, error) {
		lstatCalls++
		if lstatCalls == 2 {
			// Replace the pathname after the original identity was captured,
			// but before the atomic rename ownership check. Return the identity
			// of a distinct, simultaneously existing file so the assertion does
			// not depend on filesystem file-ID reuse after unlink/rename.
			original := tempPath + ".owned"
			if renameErr := os.Rename(tempPath, original); renameErr != nil {
				return nil, renameErr
			}
			if writeErr := os.WriteFile(tempPath, replacement, 0600); writeErr != nil {
				return nil, writeErr
			}
			return replacementInfo, nil
		}
		if lstatCalls > 2 {
			return replacementInfo, nil
		}
		return os.Lstat(path)
	}
	renameFile := func(oldPath, newPath string) error {
		renameCalls++
		return os.Rename(oldPath, newPath)
	}

	err = saveFileResourceRecoveryTaskConsumerWALRetentionAnchorWithOwnershipOpsV1(
		ctx, dir, anchor, createTemp, renameFile,
		syncResourceRecoveryTaskConsumerWALDirectoryV1, lstatFile,
	)
	if err == nil || !strings.Contains(err.Error(), "ownership changed") {
		t.Fatalf("expected temp ownership refusal, got %v", err)
	}
	if renameCalls != 0 {
		t.Fatalf("rename called %d times after ownership changed, want 0", renameCalls)
	}
	got, readErr := os.ReadFile(tempPath)
	if readErr != nil {
		t.Fatalf("replacement temp path was removed: %v", readErr)
	}
	if string(got) != string(replacement) {
		t.Fatalf("replacement temp contents changed: %q", got)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".wal-retention.anchor.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("anchor was published after temp ownership changed: %v", statErr)
	}
}


func TestWALRetentionAnchorV1RejectsSymlinkAndPreservesTarget(t *testing.T) {
 dir:=t.TempDir()
 target:=filepath.Join(t.TempDir(),"anchor.json")
 anchor,err:=NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(retentionProofForAnchorTestV1(),4,nil,time.Now().UTC())
 if err!=nil{t.Fatal(err)}
 encoded,err:=json.Marshal(anchor)
 if err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(target,encoded,0600);err!=nil{t.Fatal(err)}
 link:=filepath.Join(dir,".wal-retention.anchor.json")
 if err:=os.Symlink(target,link);err!=nil{t.Skipf("symlink unavailable: %v",err)}
 if _,err:=LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(context.Background(),dir);err==nil{
  t.Fatal("symlinked retention anchor accepted")
 }
 got,err:=os.ReadFile(target)
 if err!=nil{t.Fatal(err)}
 if string(got)!=string(encoded){t.Fatal("symlink target was modified")}
}


func TestWALRetentionAnchorTempCleanupQuarantinesReplacementV1(t *testing.T) {
 dir:=t.TempDir()
 path:=filepath.Join(dir,"anchor.tmp")
 if err:=os.WriteFile(path,[]byte("owned"),0600);err!=nil{t.Fatal(err)}
 owned,err:=os.Lstat(path);if err!=nil{t.Fatal(err)}
 replacement:=[]byte("replacement")
 renameFile:=func(source,destination string)error{
  backup:=source+".owned"
  if err:=os.Rename(source,backup);err!=nil{return err}
  if err:=os.WriteFile(source,replacement,0600);err!=nil{return err}
  return os.Rename(source,destination)
 }
 err=removeWALRetentionAnchorTempIfOwnedWithOpsV1(path,owned,renameFile,os.Lstat)
 if err==nil || !strings.Contains(err.Error(),"was replaced"){
  t.Fatalf("expected replacement detection, got %v",err)
 }
 if _,err:=os.Lstat(path);!errors.Is(err,os.ErrNotExist){
  t.Fatalf("replacement remained at original path, want quarantine: %v",err)
 }
 entries,err:=os.ReadDir(dir);if err!=nil{t.Fatal(err)}
 found:=false
 for _,entry:=range entries{
  if !entry.IsDir() || !strings.HasPrefix(entry.Name(),".wal-retention-anchor-quarantine-"){continue}
  data,readErr:=os.ReadFile(filepath.Join(dir,entry.Name(),"anchor.tmp"))
  if readErr==nil && string(data)==string(replacement){found=true}
 }
 if !found{t.Fatal("replacement was not preserved in private quarantine")}
}


func TestWALRetentionAnchorReadEnforcesDeclaredAndActualSizeLimitsV1(t *testing.T) {
	const testLimit int64 = 5

	if _, err := readWALRetentionAnchorBytesWithLimitV1(strings.NewReader("small"), testLimit+1, testLimit); err == nil {
		t.Fatal("oversized declared anchor was accepted")
	}

	// Simulate growth after Stat with a small injected limit. The test covers
	// the same extra-byte boundary without allocating the production 16 MiB cap.
	growing := strings.NewReader("123456")
	if _, err := readWALRetentionAnchorBytesWithLimitV1(growing, 0, testLimit); err == nil {
		t.Fatal("anchor growth beyond the read limit was accepted")
	}
	atLimit, err := readWALRetentionAnchorBytesWithLimitV1(strings.NewReader("12345"), testLimit, testLimit)
	if err != nil || string(atLimit) != "12345" {
		t.Fatalf("payload at exact read limit rejected: data=%q err=%v", atLimit, err)
	}
}

func TestWALRetentionAnchorEncodedSizeLimitV1(t *testing.T) {
	// Exercise the production validator's exact boundary with a small limit;
	// allocating 16 MiB merely to test len(data) needlessly slows the full suite.
	const testLimit int64 = 32
	if err := validateWALRetentionAnchorEncodedSizeWithLimitV1(make([]byte, testLimit), testLimit); err != nil {
		t.Fatalf("payload at exact limit rejected: %v", err)
	}
	if err := validateWALRetentionAnchorEncodedSizeWithLimitV1(make([]byte, testLimit+1), testLimit); err == nil {
		t.Fatal("payload above read limit accepted for persistence")
	}
	if err := validateWALRetentionAnchorEncodedSizeV1(make([]byte, 0)); err != nil {
		t.Fatalf("empty payload rejected by production size limit: %v", err)
	}
}


func TestWALRetentionAnchorTempCleanupPreservesSubstitutedQuarantineOnRenameFailureV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "anchor.tmp")
	if err := os.WriteFile(path, []byte("owned"), 0600); err != nil {
		t.Fatal(err)
	}
	owned, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	renameErr := errors.New("injected quarantine rename failure")
	var quarantineDir string
	renameFile := func(source, destination string) error {
		quarantineDir = filepath.Dir(destination)
		// Replace the empty quarantine directory with a regular file. This
		// exercises pathname substitution without Windows symlink privileges.
		if err := os.Remove(quarantineDir); err != nil {
			return err
		}
		if err := os.WriteFile(quarantineDir, []byte("substituted quarantine"), 0600); err != nil {
			return err
		}
		return renameErr
	}

	err = removeWALRetentionAnchorTempIfOwnedWithOpsV1(path, owned, renameFile, os.Lstat)
	if !errors.Is(err, renameErr) {
		t.Fatalf("cleanup error = %v, want injected rename error", err)
	}
	info, err := os.Lstat(quarantineDir)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("substituted quarantine file was not preserved: info=%v err=%v", info, err)
	}
	if data, err := os.ReadFile(quarantineDir); err != nil || string(data) != "substituted quarantine" {
		t.Fatalf("substituted quarantine contents changed: data=%q err=%v", data, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "owned" {
		t.Fatalf("source temp file changed: data=%q err=%v", data, err)
	}
}

func TestWALRetentionAnchorTempCleanupPreservesSubstitutedQuarantineAfterRemovalV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "anchor.tmp")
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
		// Preserve the moved owned file outside the quarantine directory,
		// then replace the emptied directory pathname with a fresh directory.
		preservedPath = destination + ".preserved"
		if err := os.Rename(destination, preservedPath); err != nil {
			return err
		}
		// Rename the emptied quarantine directory aside instead of removing
		// it. Windows may retain directory handles/metadata long enough for
		// Remove to fail even though its visible contents are empty.
		// Installing a fresh directory at the original pathname models the
		// substitution race without depending on directory unlink behavior.
		displacedDir := quarantineDir + ".preserved"
		if err := os.Rename(quarantineDir, displacedDir); err != nil {
			return err
		}
		preservedPath = filepath.Join(displacedDir, filepath.Base(preservedPath))
		return os.Mkdir(quarantineDir, 0700)
	}

	if err := removeWALRetentionAnchorTempIfOwnedWithOpsV1(path, owned, renameFile, os.Lstat); err == nil || !strings.Contains(err.Error(), "inspect quarantined") {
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
		t.Fatalf("source temp path still exists after quarantine: %v", err)
	}
}
