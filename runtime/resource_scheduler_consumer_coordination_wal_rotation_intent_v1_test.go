package runtime

import (
	"bytes"
	"crypto/sha256"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testWALRotationIntentV1(t *testing.T, directories ...string) ResourceRecoveryTaskConsumerWALRotationIntentV1 {
	t.Helper()
	dir := ""
	if len(directories) > 0 && directories[0] != "" {
		dir = directories[0]
	} else {
		dir = t.TempDir()
	}
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 11, Payload: []byte("eleven")})
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil { t.Fatal(err) }
	if consumed != len(data) || len(frames) == 0 { t.Fatal("test WAL segment fixture is incomplete") }
	// This helper builds protocol fixtures, not a segment durability test.
	// Avoid a real directory fsync here so tests that inject intent-directory
	// open/sync failures do not block in unrelated fixture setup on Windows.
	if err := os.WriteFile(filepath.Join(dir, "active-1.wal"), data, 0600); err != nil { t.Fatal(err) }
	sealed := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "active-1", FileName: "active-1.wal",
		FirstSequence: frames[0].Sequence, LastSequence: frames[len(frames)-1].Sequence,
		FrameCount: uint64(len(frames)), ByteSize: uint64(len(data)),
		SHA256: sha256.Sum256(data), SealedAt: time.Now().UTC(),
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{sealed},
	}); err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	return ResourceRecoveryTaskConsumerWALRotationIntentV1{
		Version: resourceRecoveryTaskConsumerWALRotationIntentVersionV1,
		RotationID: "rotation-001", Phase: ResourceRecoveryTaskConsumerWALRotationPreparedV1,
		SourceGeneration: 4, TargetGeneration: 5, Sealed: sealed,
		NextActiveSegmentID: "active-2", NextActiveFileName: "active-2.wal",
		CreatedAt: now, UpdatedAt: now,
	}
}

type walRotationIntentTestDirectoryV1 struct{}

func (walRotationIntentTestDirectoryV1) Sync() error  { return nil }
func (walRotationIntentTestDirectoryV1) Close() error { return nil }

func TestWALRotationIntentV1DurablePhaseProgression(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t)
	ops := defaultWALRotationIntentFileOpsV1()
	// This test asserts the durable phase protocol and atomic publication;
	// platform-specific directory fsync behavior is covered independently.
	ops.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	save := func(next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, ops)
	}
	if err := save(intent); err != nil { t.Fatal(err) }
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.RotationID != intent.RotationID || loaded.Phase != ResourceRecoveryTaskConsumerWALRotationPreparedV1 { t.Fatalf("unexpected loaded intent: %+v", loaded) }

	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := save(intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = intent.CreatedAt.Add(2*time.Second)
	if err := save(intent); err != nil { t.Fatal(err) }
	loaded, err = LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 { t.Fatalf("phase was not durably advanced: %s", loaded.Phase) }
}

func TestWALRotationIntentV1RejectsRegressionAndIdentityMutation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t, dir)
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(filepath.Join(dir, ".wal-rotation.lock"))
	if err != nil { t.Fatal(err) }
	defer func() {
		if err := lock.release(); err != nil { t.Errorf("release WAL rotation lock: %v", err) }
	}()
	ops := defaultWALRotationIntentFileOpsV1()
	// This test validates rejection rules, not platform directory fsync.
	// Keep real atomic file publication while making the directory barrier deterministic.
	ops.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	save := func(next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, ops)
	}
	if err := save(intent); err != nil { t.Fatal(err) }

	regressed := intent
	regressed.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	regressed.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := save(regressed); err != nil { t.Fatal(err) }
	regressed.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	regressed.UpdatedAt = intent.CreatedAt.Add(2 * time.Second)
	if err := save(regressed); err != nil { t.Fatal(err) }
	regressed.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	regressed.UpdatedAt = intent.CreatedAt.Add(3 * time.Second)
	if err := save(regressed); err == nil { t.Fatal("phase regression was accepted") }

	mutated := regressed
	mutated.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	mutated.NextActiveSegmentID = "forged-active"
	if err := save(mutated); err == nil { t.Fatal("intent identity mutation was accepted") }
}

func TestWALRotationIntentV1SamePhaseRetryRequiresStableTimestamp(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".wal-rotation.intent.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// An exact retry is accepted so the writer can complete the directory
	// Sync after an uncertain prior result without replacing the visible file.
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatalf("exact same-phase retry failed: %v", err)
	}
	afterRetry, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, afterRetry) {
		t.Fatal("exact same-phase retry changed the durable intent bytes")
	}

	mutated := intent
	mutated.UpdatedAt = intent.UpdatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, mutated); err == nil {
		t.Fatal("same-phase timestamp-only rewrite was accepted")
	}
	afterRejected, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, afterRejected) {
		t.Fatal("rejected same-phase rewrite changed the durable intent")
	}
}

func TestWALRotationIntentV1RejectsTimestampRegression(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t)
	intent.UpdatedAt = intent.CreatedAt.Add(2 * time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}

	before, err := os.ReadFile(filepath.Join(dir, ".wal-rotation.intent.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []ResourceRecoveryTaskConsumerWALRotationIntentV1{
		func() ResourceRecoveryTaskConsumerWALRotationIntentV1 {
			next := intent
			next.UpdatedAt = intent.UpdatedAt.Add(-time.Second)
			return next
		}(),
		func() ResourceRecoveryTaskConsumerWALRotationIntentV1 {
			next := intent
			next.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
			next.UpdatedAt = intent.UpdatedAt.Add(-time.Nanosecond)
			return next
		}(),
	} {
		if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, candidate); err == nil {
			t.Fatal("WAL rotation intent accepted a regressing update timestamp")
		}
		after, readErr := os.ReadFile(filepath.Join(dir, ".wal-rotation.intent.json"))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !bytes.Equal(before, after) {
			t.Fatal("rejected timestamp regression changed the durable intent")
		}
	}
}

func TestWALRotationIntentV1RejectsCorruptJournal(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, ".wal-rotation.intent.json")
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil { t.Fatal(err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err == nil { t.Fatal("corrupt intent journal was accepted") }
}

type walRotationIntentFaultTempV1 struct {
	walRotationIntentTempFileV1
	stage string
	failure error
}
func (f walRotationIntentFaultTempV1) Chmod(mode os.FileMode) error { if f.stage=="chmod" { return f.failure }; return f.walRotationIntentTempFileV1.Chmod(mode) }
func (f walRotationIntentFaultTempV1) Write(data []byte) (int,error) {
	if f.stage=="write" { return 0,f.failure }
	if f.stage=="short-write" { n:=len(data)/2; _,err:=f.walRotationIntentTempFileV1.Write(data[:n]); return n,err }
	return f.walRotationIntentTempFileV1.Write(data)
}
func (f walRotationIntentFaultTempV1) Sync() error { if f.stage=="sync" || f.stage=="remove" { return f.failure }; return f.walRotationIntentTempFileV1.Sync() }
func (f walRotationIntentFaultTempV1) Close() error { err:=f.walRotationIntentTempFileV1.Close(); if f.stage=="close" { return f.failure }; return err }


type walRotationIntentReplaceOnSyncTempV1 struct {
	walRotationIntentTempFileV1
	path string
	replacement []byte
}
func (f walRotationIntentReplaceOnSyncTempV1) Sync() error {
	return f.walRotationIntentTempFileV1.Sync()
}

func (f walRotationIntentReplaceOnSyncTempV1) Close() error {
	if err := f.walRotationIntentTempFileV1.Close(); err != nil { return err }
	// Build the replacement as a separate file first. Remove-and-recreate at
	// the same pathname can immediately reuse a Windows file ID, making
	// os.SameFile unable to distinguish the replacement from the owned temp.
	replacementFile, err := os.CreateTemp(filepath.Dir(f.path), ".wal-rotation-replacement-*.tmp")
	if err != nil { return err }
	replacementPath := replacementFile.Name()
	if _, err := replacementFile.Write(f.replacement); err != nil {
		_ = replacementFile.Close()
		_ = os.Remove(replacementPath)
		return err
	}
	if err := replacementFile.Close(); err != nil {
		_ = os.Remove(replacementPath)
		return err
	}
	if err := os.Remove(f.path); err != nil {
		_ = os.Remove(replacementPath)
		return err
	}
	if err := os.Rename(replacementPath, f.path); err != nil {
		_ = os.Remove(replacementPath)
		return err
	}
	return nil
}

func TestWALRotationIntentV1DoesNotPublishOrRemoveReplacedTempPath(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t)
	setupOps := defaultWALRotationIntentFileOpsV1()
	setupOps.openDir = func(string) (walRotationIntentDirectoryV1, error) { return walRotationIntentTestDirectoryV1{}, nil }
	if err := saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, intent, setupOps); err != nil { t.Fatal(err) }
	path := filepath.Join(dir, ".wal-rotation.intent.json")
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	replacement := []byte("replacement owned by another process")
	ops := defaultWALRotationIntentFileOpsV1()
	// This case must stop at the temp identity check. If a regression
	// publishes the replacement, avoid a real Windows directory Sync hang
	// and let the assertion report the publication bug deterministically.
	ops.openDir = func(string) (walRotationIntentDirectoryV1, error) { return walRotationIntentTestDirectoryV1{}, nil }
	var tempPath string
	ops.createTemp = func(directory, pattern string) (walRotationIntentTempFileV1, error) {
		file, err := os.CreateTemp(directory, pattern)
		if err != nil { return nil, err }
		tempPath = file.Name()
		return walRotationIntentReplaceOnSyncTempV1{walRotationIntentTempFileV1:file, path:tempPath, replacement:replacement}, nil
	}
	renameCalls := 0
	ops.rename = func(oldPath, newPath string) error {
		renameCalls++
		return os.Rename(oldPath, newPath)
	}
	next := intent
	next.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	next.UpdatedAt = next.CreatedAt.Add(time.Second)
	err = saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, ops)
	if err == nil || !strings.Contains(err.Error(), "identity changed") {
		t.Fatalf("expected temp ownership refusal, got %v", err)
	}
	if renameCalls != 0 { t.Fatalf("rename called %d times after temp path replacement", renameCalls) }
	got, readErr := os.ReadFile(tempPath)
	if readErr != nil { t.Fatalf("replacement temp path was removed: %v", readErr) }
	if !bytes.Equal(got, replacement) { t.Fatalf("replacement temp contents changed: %q", got) }
	after, readErr := os.ReadFile(path)
	if readErr != nil { t.Fatal(readErr) }
	if !bytes.Equal(before, after) { t.Fatal("committed intent changed after temp path replacement") }
}

type walRotationIntentFaultDirV1 struct { syncErr, closeErr error }
func (d walRotationIntentFaultDirV1) Sync() error { return d.syncErr }
func (d walRotationIntentFaultDirV1) Close() error { return d.closeErr }

func TestWALRotationIntentV1AtomicPersistenceFaultMatrix(t *testing.T) {
	for _, stage := range []string{"create","chmod","write","short-write","sync","close","rename"} {
		t.Run(stage,func(t *testing.T) {
			ctx:=context.Background(); dir:=t.TempDir(); intent:=testWALRotationIntentV1(t)
			// The initial durable record is fixture setup, not the fault under
			// test. Keep its directory barrier deterministic so Windows directory
			// Sync cannot block before the injected chmod/write/etc. operation.
			setupOps:=defaultWALRotationIntentFileOpsV1()
			setupOps.openDir=func(string)(walRotationIntentDirectoryV1,error){return walRotationIntentTestDirectoryV1{},nil}
			if err:=saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx,dir,intent,setupOps); err!=nil { t.Fatal(err) }
			path:=filepath.Join(dir,".wal-rotation.intent.json"); before,err:=os.ReadFile(path); if err!=nil { t.Fatal(err) }
			failure:=fmt.Errorf("injected %s failure",stage); ops:=defaultWALRotationIntentFileOpsV1()
			// Every injected failure in this matrix occurs before publication.
			// Keep the directory durability boundary isolated too, so an
			// accidental fallthrough fails the assertion instead of blocking
			// on Windows directory-handle Sync.
			ops.openDir=func(string)(walRotationIntentDirectoryV1,error){return walRotationIntentTestDirectoryV1{},nil}
			// Avoid reopening the already-verified fixture through the platform
			// file identity path; committed bytes are checked below.
			ops.loadIntent=func(context.Context,string)(ResourceRecoveryTaskConsumerWALRotationIntentV1,error){
				return intent,nil
			}
			ops.createTemp=func(d,p string)(walRotationIntentTempFileV1,error){
				if stage=="create" { return nil,failure }
				f,e:=os.CreateTemp(d,p); if e!=nil{return nil,e}; return walRotationIntentFaultTempV1{walRotationIntentTempFileV1:f,stage:stage,failure:failure},nil
			}
			if stage=="rename" { ops.rename=func(string,string)error{return failure} }
						next:=intent; next.Phase=ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1; next.UpdatedAt=next.CreatedAt.Add(time.Second)
			got:=saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx,dir,next,ops)
			// A silent short write produces io.ErrShortWrite rather than the
			// injected value: production detects the truncated write itself.
			if stage=="short-write" {
				if !errors.Is(got,io.ErrShortWrite) { t.Fatalf("short write not reported: %v",got) }
			} else if !errors.Is(got,failure) { t.Fatalf("injected cause not preserved: %v",got) }
			after,err:=os.ReadFile(path); if err!=nil { t.Fatal(err) }; if !bytes.Equal(before,after) { t.Fatal("pre-rename failure changed committed intent") }
		})
	}
}

func TestWALRotationIntentV1DirectoryFailuresAreDurabilityUncertain(t *testing.T) {
	for _,stage:=range []string{"open","sync","close","sync-close"} {
		t.Run(stage,func(t *testing.T) {
			ctx:=context.Background(); dir:=t.TempDir(); intent:=testWALRotationIntentV1(t, dir)
			openErr:=fmt.Errorf("open failure"); syncErr:=fmt.Errorf("sync failure"); closeErr:=fmt.Errorf("close failure")
			ops:=defaultWALRotationIntentFileOpsV1()
			// This test targets only the post-rename directory durability boundary.
			// Keep the initial absent-intent lookup independent of verified-open behavior.
			ops.loadIntent = func(context.Context, string) (ResourceRecoveryTaskConsumerWALRotationIntentV1, error) {
				return ResourceRecoveryTaskConsumerWALRotationIntentV1{}, os.ErrNotExist
			}
			switch stage {
			case "open": ops.openDir=func(string)(walRotationIntentDirectoryV1,error){return nil,openErr}
			case "sync": ops.openDir=func(string)(walRotationIntentDirectoryV1,error){return walRotationIntentFaultDirV1{syncErr:syncErr},nil}
			case "close": ops.openDir=func(string)(walRotationIntentDirectoryV1,error){return walRotationIntentFaultDirV1{closeErr:closeErr},nil}
			case "sync-close": ops.openDir=func(string)(walRotationIntentDirectoryV1,error){return walRotationIntentFaultDirV1{syncErr:syncErr,closeErr:closeErr},nil}
			}
			got:=saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx,dir,intent,ops)
			if !errors.Is(got,ErrResourceRecoveryTaskConsumerWALRotationIntentDurabilityUncertainV1) { t.Fatalf("expected uncertain outcome: %v",got) }
			switch stage {
			case "open": if !errors.Is(got,openErr){t.Fatalf("open cause lost: %v",got)}
			case "sync": if !errors.Is(got,syncErr){t.Fatalf("sync cause lost: %v",got)}
			case "close": if !errors.Is(got,closeErr){t.Fatalf("close cause lost: %v",got)}
			case "sync-close": if !errors.Is(got,syncErr)||!errors.Is(got,closeErr){t.Fatalf("sync/close causes lost: %v",got)}
			}
			installed, err := os.ReadFile(filepath.Join(dir, ".wal-rotation.intent.json"))
			if err != nil { t.Fatalf("renamed intent not visible after uncertain result: %v", err) }
			var persisted ResourceRecoveryTaskConsumerWALRotationIntentV1
			if err := json.Unmarshal(installed, &persisted); err != nil { t.Fatalf("decode installed intent after uncertain result: %v", err) }
			if err := ValidateResourceRecoveryTaskConsumerWALRotationIntentV1(persisted); err != nil { t.Fatalf("validate installed intent after uncertain result: %v", err) }
			if persisted.RotationID != intent.RotationID || persisted.Phase != intent.Phase { t.Fatalf("installed intent identity/phase mismatch: %+v", persisted) }
		})
	}
}

func TestWALRotationIntentV1CleanupFailureJoinsPrimaryError(t *testing.T) {
	ctx:=context.Background(); dir:=t.TempDir(); intent:=testWALRotationIntentV1(t)
	ops:=defaultWALRotationIntentFileOpsV1()
	ops.openDir=func(string)(walRotationIntentDirectoryV1,error){return walRotationIntentTestDirectoryV1{},nil}
	if err:=saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx,dir,intent,ops); err!=nil { t.Fatal(err) }
	path:=filepath.Join(dir,".wal-rotation.intent.json"); before,err:=os.ReadFile(path); if err!=nil { t.Fatal(err) }
	primaryErr:=fmt.Errorf("primary sync failure"); cleanupErr:=fmt.Errorf("temp cleanup failure")
	ops.createTemp=func(d,p string)(walRotationIntentTempFileV1,error) {
		f,e:=os.CreateTemp(d,p); if e!=nil{return nil,e}
		return walRotationIntentFaultTempV1{walRotationIntentTempFileV1:f,stage:"sync",failure:primaryErr},nil
	}
	ops.remove=func(string)error{return cleanupErr}
	next:=intent; next.Phase=ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1; next.UpdatedAt=next.CreatedAt.Add(time.Second)
	got:=saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx,dir,next,ops)
	if !errors.Is(got,primaryErr)||!errors.Is(got,cleanupErr) { t.Fatalf("primary and cleanup causes must both survive: %v",got) }
	after,err:=os.ReadFile(path); if err!=nil { t.Fatal(err) }; if !bytes.Equal(before,after) { t.Fatal("cleanup failure changed committed intent") }
}

func TestWALRotationIntentV1RejectsManifestDigestMutation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t)
	intent.SourceManifestHash = [32]byte{1}
	intent.TargetManifestHash = [32]byte{2}
	ops := defaultWALRotationIntentFileOpsV1()
	// This test checks immutable digest identity, not platform directory-fsync
	// behavior. Keep the publication boundary deterministic like the adjacent
	// phase-progression test; real directory durability is covered separately.
	ops.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	save := func(next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, ops)
	}
	if err := save(intent); err != nil { t.Fatal(err) }
	mutated := intent
	mutated.TargetManifestHash[0] ^= 0xff
	mutated.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	mutated.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := save(mutated); err == nil {
		t.Fatal("rotation intent accepted a changed target manifest digest")
	}
	incomplete := testWALRotationIntentV1(t)
	incomplete.SourceManifestHash = [32]byte{1}
	if err := ValidateResourceRecoveryTaskConsumerWALRotationIntentV1(incomplete); err == nil {
		t.Fatal("rotation intent accepted only one side of manifest digest binding")
	}
}

func TestClearCommittedWALRotationIntentRequiresExactTargetDigest(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// This test checks digest authorization, not platform directory-fsync
	// behavior. Construct a store with deterministic durability callbacks so
	// neither initial manifest publication nor lock-directory syncing depends
	// on Windows directory-handle semantics.
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{
		path: filepath.Join(dir, "wal.manifest.json"),
		syncDirectory: func(string) error { return nil },
		lockDirectorySync: func(string) error { return nil },
		createTemp: func(directory, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) {
			return os.CreateTemp(directory, pattern)
		},
		renameFile: os.Rename,
		removeFile: os.Remove,
		removeLock: os.Remove,
		openManifestFile: func(path string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error) {
			return os.Open(path)
		},
	}
	store.persist = store.writeAtomic
	if err := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1()); err != nil {
		t.Fatalf("initialize test WAL manifest: %v", err)
	}
	var err error
	intentOps := defaultWALRotationIntentFileOpsV1()
	intentOps.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	saveIntent := func(next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, intentOps)
	}
	source, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	intent := testWALRotationIntentV1(t)
	target := source
	target.Generation = 1
	target.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{intent.Sealed}
	target.ActiveSegmentID = intent.NextActiveSegmentID
	target.ActiveFileName = intent.NextActiveFileName
	target.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	sourceHash, err := WALManifestDigestV1(source)
	if err != nil { t.Fatal(err) }
	targetHash, err := WALManifestDigestV1(target)
	if err != nil { t.Fatal(err) }
	intent.SourceGeneration = source.Generation
	intent.TargetGeneration = target.Generation
	intent.SourceManifestHash = sourceHash
	intent.TargetManifestHash = targetHash
	if err := store.CompareAndSwap(ctx, source.Generation, target); err != nil { t.Fatal(err) }
	// Build the durable intent through every protocol phase. A first write
	// directly at Committed is invalid even when the Manifest already moved.
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationPreparedV1
	if err := saveIntent(intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := saveIntent(intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = intent.CreatedAt.Add(2 * time.Second)
	intent.TargetManifestHash[0] ^= 0xff
	// Simulate on-disk corruption, not a legal protocol update. The public
	// Save API correctly rejects changing immutable intent identity.
	corruptBytes, err := json.Marshal(intent)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, ".wal-rotation.intent.json"), corruptBytes, 0600); err != nil { t.Fatal(err) }
	if err := clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, store, intentOps); err == nil {
		t.Fatal("committed rotation intent was cleared against a different target Manifest digest")
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("mismatched intent should remain available for reconciliation: %v", err)
	}
}

func TestClearCommittedWALRotationIntentRemoveFailurePreservesIntent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	// This test isolates the intent unlink failure, not Manifest directory
	// durability. Keep both Manifest directory barriers deterministic on
	// Windows; their real durability behavior is covered by dedicated tests.
	store.syncDirectory = func(string) error { return nil }
	store.lockDirectorySync = func(string) error { return nil }
	setupOps := defaultWALRotationIntentFileOpsV1()
	setupOps.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	saveIntent := func(next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, setupOps)
	}
	source, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	intent := testWALRotationIntentV1(t)
	// This test isolates intent unlink failure; ownership-tombstone creation
	// is covered separately. A legacy tokenless intent avoids coupling this
	// boundary test to the additional sidecar publication protocol.
	intent.ActiveCreationToken = ""
	target := source
	target.Generation = source.Generation + 1
	target.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), source.Segments...), intent.Sealed)
	target.ActiveSegmentID = intent.NextActiveSegmentID
	target.ActiveFileName = intent.NextActiveFileName
	target.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	intent.SourceGeneration = source.Generation
	intent.TargetGeneration = target.Generation
	intent.SourceManifestHash, err = WALManifestDigestV1(source)
	if err != nil { t.Fatal(err) }
	intent.TargetManifestHash, err = WALManifestDigestV1(target)
	if err != nil { t.Fatal(err) }
	if err := store.CompareAndSwap(ctx, source.Generation, target); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationPreparedV1
	if err := saveIntent(intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := saveIntent(intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = intent.CreatedAt.Add(2*time.Second)
	if err := saveIntent(intent); err != nil { t.Fatal(err) }

	path := filepath.Join(dir, ".wal-rotation.intent.json")
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	removeErr := errors.New("injected unlink failure")
	ops := defaultWALRotationIntentFileOpsV1()
	ops.remove = func(string) error { return removeErr }
	got := clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, store, ops)
	if !errors.Is(got, removeErr) { t.Fatalf("pre-unlink error was not preserved: %v", got) }
	if errors.Is(got, ErrResourceRecoveryTaskConsumerWALRotationIntentClearDurabilityUncertainV1) {
		t.Fatalf("pre-unlink failure was incorrectly classified as post-unlink uncertainty: %v", got)
	}
	after, err := os.ReadFile(path)
	if err != nil { t.Fatalf("intent was removed after unlink failure: %v", err) }
	if !bytes.Equal(before, after) { t.Fatal("intent bytes changed after unlink failure") }
}

func TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain(t *testing.T) {
	// Build the durable committed fixture once. Reopening the Manifest store
	// and replaying three atomic intent publications for every fault stage
	// needlessly multiplies Windows lock/directory-handle latency under the
	// package's short 10-second test timeout.
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	store.syncDirectory = func(string) error { return nil }
	store.lockDirectorySync = func(string) error { return nil }
	setupOps := defaultWALRotationIntentFileOpsV1()
	setupOps.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	source, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	intent := testWALRotationIntentV1(t)
	// Keep this test focused on post-unlink directory durability. Ownership
	// tombstone cleanup has separate lifecycle-lock coverage.
	intent.ActiveCreationToken = ""
	target := source
	target.Generation = source.Generation + 1
	target.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), source.Segments...), intent.Sealed)
	target.ActiveSegmentID = intent.NextActiveSegmentID
	target.ActiveFileName = intent.NextActiveFileName
	target.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	intent.SourceGeneration = source.Generation
	intent.TargetGeneration = target.Generation
	intent.SourceManifestHash, err = WALManifestDigestV1(source)
	if err != nil { t.Fatal(err) }
	intent.TargetManifestHash, err = WALManifestDigestV1(target)
	if err != nil { t.Fatal(err) }
	if err := store.CompareAndSwap(ctx, source.Generation, target); err != nil { t.Fatal(err) }
	saveIntent := func(next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, next, setupOps)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationPreparedV1
	if err := saveIntent(intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := saveIntent(intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = intent.CreatedAt.Add(2*time.Second)
	if err := saveIntent(intent); err != nil { t.Fatal(err) }
	committedBytes, err := json.Marshal(intent)
	if err != nil { t.Fatal(err) }
	intentPath := filepath.Join(dir, ".wal-rotation.intent.json")

	for _, stage := range []string{"open", "sync", "close", "sync-close"} {
		t.Run(stage, func(t *testing.T) {
			// Clearing unlinks the intent even when the subsequent directory
			// durability barrier fails. Recreate the same already-committed
			// fixture directly; publication fault behavior is covered elsewhere.
			if err := os.WriteFile(intentPath, committedBytes, 0600); err != nil { t.Fatal(err) }
			injected := fmt.Errorf("injected %s failure", stage)
			ops := defaultWALRotationIntentFileOpsV1()
			// This fault matrix is specifically about the post-unlink directory
			// barrier. The committed Manifest was validated during fixture setup;
			// avoid reacquiring the Windows directory-backed Manifest lock for
			// every stage, which otherwise obscures the injected Close boundary.
			// Intent parsing and file-identity validation have their own
			// coverage. This matrix targets only the post-unlink directory
			// durability boundary, so provide the already-validated committed
			// value instead of reopening the intent file on Windows.
			ops.loadIntent = func(context.Context, string) (ResourceRecoveryTaskConsumerWALRotationIntentV1, error) {
				t.Logf("[%s] use validated committed intent fixture", stage)
				return intent, nil
			}
			ops.loadManifest = func(context.Context, *FileResourceRecoveryTaskConsumerWALManifestStoreV1) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
				t.Logf("[%s] load manifest fixture", stage)
				return target, nil
			}
			ops.remove = func(path string) error {
				t.Logf("[%s] unlink enter", stage)
				err := os.Remove(path)
				t.Logf("[%s] unlink exit err=%v", stage, err)
				return err
			}
			ops.openDir = func(string) (walRotationIntentDirectoryV1, error) {
				t.Logf("[%s] open directory", stage)
				if stage == "open" { return nil, injected }
				return walRotationIntentFaultDirV1{
					syncErr: func() error { t.Logf("[%s] directory Sync", stage); if stage == "sync" || stage == "sync-close" { return injected }; return nil }(),
					closeErr: func() error { t.Logf("[%s] directory Close", stage); if stage == "close" || stage == "sync-close" { return injected }; return nil }(),
				}, nil
			}
			t.Logf("post-unlink durability stage %q: invoking clear", stage)
			got := clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, store, ops)
			t.Logf("post-unlink durability stage %q: clear returned", stage)
			if !errors.Is(got, ErrResourceRecoveryTaskConsumerWALRotationIntentClearDurabilityUncertainV1) {
				t.Fatalf("expected post-unlink durability uncertainty, got %v", got)
			}
			if !errors.Is(got, injected) { t.Fatalf("injected cause lost: %v", got) }
			if _, err := os.Stat(intentPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("intent should be unlinked despite uncertain directory durability: %v", err)
			}
		})
	}
}

func TestWALRotationIntentNextUpdatedAtSurvivesClockRollback(t *testing.T) {
	previous := time.Date(2026, 12, 7, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	rolledBack := previous.Add(-5 * time.Minute)
	got := nextWALRotationIntentUpdatedAtV1(previous, rolledBack)
	if !got.Equal(previous) {
		t.Fatalf("clock rollback moved durable timestamp backwards: got %s, want %s", got, previous)
	}
	if got.Location() != time.UTC {
		t.Fatalf("clamped timestamp is not normalized to UTC: %s", got.Location())
	}
	advanced := previous.Add(time.Second)
	got = nextWALRotationIntentUpdatedAtV1(previous, advanced)
	if !got.Equal(advanced) {
		t.Fatalf("forward clock update was not preserved: got %s, want %s", got, advanced)
	}
}


func TestWALRotationIntentRetirementV1UsesLifecycleFences(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }

	t.Run("active reader blocks retirement", func(t *testing.T) {
		lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
		if err != nil { t.Fatal(err) }
		err = RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store)
		if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALActiveReadersV1) {
			t.Fatalf("retirement did not honor active reader lease: %v", err)
		}
		if err := lease.Release(); err != nil { t.Fatal(err) }
	})

	t.Run("retention fence blocks retirement", func(t *testing.T) {
		fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(dir)
		if err != nil { t.Fatal(err) }
		err = RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store)
		if err == nil { t.Fatal("retirement bypassed active retention fence") }
		if releaseErr := fence.release(); releaseErr != nil { t.Fatal(releaseErr) }
	})

	t.Run("rotation lock serializes retirement", func(t *testing.T) {
		// This assertion is about lifecycle lock ordering and O_EXCL
		// contention, not host directory-fsync latency. Keep real lock files,
		// inode checks, and release semantics while making directory barriers
		// deterministic on Windows.
		lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
		lockOps.syncDirectory = func(string) error { return nil }
		lockOps.acquireGate = func(string) (func() error, error) { return func() error { return nil }, nil }
		acquireLock := func(path string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
			return acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, lockOps)
		}
		lifecycleOps := walRotationIntentRetirementLifecycleLockOpsV1{
			acquireRetentionFence: func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
				t.Log("retirement: acquire retention fence")
				lock, err := acquireLock(filepath.Join(directory, resourceRecoveryTaskConsumerWALRetentionFenceNameV1))
				t.Logf("retirement: retention fence result err=%v", err)
				return lock, err
			},
			acquireReaderGate: func(directory string) (*FileResourceRecoveryTaskConsumerWALReaderGateV1, error) {
				t.Log("retirement: acquire reader gate")
				lock, err := acquireLock(filepath.Join(directory, resourceRecoveryTaskConsumerWALReaderGateV1))
				if err != nil { t.Logf("retirement: reader gate lock err=%v", err); return nil, err }
				t.Log("retirement: reader gate acquired")
				return &FileResourceRecoveryTaskConsumerWALReaderGateV1{directory: directory, lock: lock}, nil
			},
			acquireRotationLock: func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
				t.Log("retirement: acquire rotation lock")
				lock, err := acquireLock(filepath.Join(directory, ".wal-rotation.lock"))
				t.Logf("retirement: rotation lock result err=%v", err)
				return lock, err
			},
		}
		t.Log("retirement: create held rotation lock")
		lock, err := acquireLock(filepath.Join(dir, ".wal-rotation.lock"))
		if err != nil { t.Fatal(err) }
		t.Log("retirement: held rotation lock acquired; invoking retirement")
		err = retireCommittedWALRotationIntentWithLifecycleLockOpsV1(ctx, dir, store, lifecycleOps)
		t.Logf("retirement: invocation returned err=%v", err)
		if !errors.Is(err, os.ErrExist) {
			t.Fatalf("retirement did not contend on shared rotation lock: %v", err)
		}
		if err := lock.release(); err != nil { t.Fatal(err) }
	})
}

func TestWALRotationIntentRetirementV1RejectsCanceledContextBeforeMutation(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled retirement context was not preserved: %v", err)
	}
	for _, name := range []string{".wal-rotation.lock", ".wal-retention.lock", ".wal-retention.readers.gate.lock"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("canceled retirement left lifecycle artifact %s: %v", name, err)
		}
	}
}


func TestWALRotationIntentRetirementV1ReleasesAllLifecycleLocksOnSuccess(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }

	// No intent is an idempotent retirement: it must still acquire and release
	// the complete lifecycle barrier without leaving coordination artifacts.
	// Keep the real O_EXCL lock ownership, inode verification, and unlink path,
	// but omit directory Sync here: this test asserts lock lifecycle, while
	// directory durability is covered by the dedicated lock durability tests.
	lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	lockOps.syncDirectory = func(string) error { return nil }
	acquireTestLock := func(path string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
		return acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, lockOps)
	}
	absolute, err := filepath.Abs(dir)
	if err != nil { t.Fatal(err) }
	lockCallbacks := walRotationIntentRetirementLifecycleLockOpsV1{
		acquireRetentionFence: func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
			return acquireTestLock(filepath.Join(directory, ".wal-retention.lock"))
		},
		acquireReaderGate: func(directory string) (*FileResourceRecoveryTaskConsumerWALReaderGateV1, error) {
			if err := os.MkdirAll(directory, 0700); err != nil { return nil, err }
			lock, err := acquireTestLock(filepath.Join(directory, resourceRecoveryTaskConsumerWALReaderGateV1))
			if err != nil { return nil, err }
			return &FileResourceRecoveryTaskConsumerWALReaderGateV1{directory: directory, lock: lock}, nil
		},
		acquireRotationLock: func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
			return acquireTestLock(filepath.Join(directory, ".wal-rotation.lock"))
		},
	}
	if err := retireCommittedWALRotationIntentWithLifecycleLockOpsV1(ctx, absolute, store, lockCallbacks); err != nil {
		t.Fatalf("idempotent retirement without an intent failed: %v", err)
	}
	for _, name := range []string{
		".wal-retention.lock",
		resourceRecoveryTaskConsumerWALReaderGateV1,
		".wal-rotation.lock",
	} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("successful retirement left lifecycle lock %s behind: %v", name, err)
		}
	}
}


func TestWALRotationIntentRetirementV1ReleasesLifecycleLocksAfterIntentLoadFailure(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "wal.manifest.json"))
	if err != nil { t.Fatal(err) }
	intentPath := filepath.Join(dir, ".wal-rotation.intent.json")
	if err := os.WriteFile(intentPath, []byte("{malformed"), 0600); err != nil { t.Fatal(err) }

	if err := RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, store); err == nil {
		t.Fatal("retirement accepted a malformed durable intent")
	}
	if _, err := os.Stat(intentPath); err != nil {
		t.Fatalf("failed retirement removed the malformed intent needed for diagnosis: %v", err)
	}
	for _, name := range []string{
		".wal-retention.lock",
		resourceRecoveryTaskConsumerWALReaderGateV1,
		".wal-rotation.lock",
	} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("failed retirement leaked lifecycle lock %s: %v", name, err)
		}
	}
}


func TestLoadWALRotationIntentV1RejectsDuplicateJSONKeys(t *testing.T) {
	fixtures := []struct {
		name string
		data string
	}{
		{
			name: "duplicate top-level phase",
			data: `{"version":1,"phase":"prepared","phase":"committed"}`,
		},
		{
			name: "duplicate nested sealed identity",
			data: `{"sealed_segment":{"id":"first","i\u0064":"second"}}`,
		},
		{
			name: "escaped-equivalent top-level key",
			data: `{"version":1,"versio\u006e":1}`,
		},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ".wal-rotation.intent.json")
			if err := os.WriteFile(path, []byte(fixture.data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(context.Background(), dir); err == nil {
				t.Fatal("loader accepted duplicate JSON object keys")
			}
		})
	}
}


func TestLoadWALRotationIntentV1RejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "outside.json")
	link := filepath.Join(dir, ".wal-rotation.intent.json")
	intent := testWALRotationIntentV1(t)
	data, err := json.Marshal(intent)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(target, data, 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(context.Background(), dir); err == nil {
		t.Fatal("rotation intent loader followed a symlink")
	}
	got, err := os.ReadFile(target)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, data) {
		t.Fatal("reading a symlinked intent modified its target")
	}
}

func TestLoadWALRotationIntentV1RejectsNonRegularFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".wal-rotation.intent.json")
	if err := os.Mkdir(path, 0700); err != nil { t.Fatal(err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(context.Background(), dir); err == nil {
		t.Fatal("rotation intent loader accepted a directory")
	}
}


func TestWALRotationIntentV1RetriesAfterDirectorySyncUncertainty(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	initial := testWALRotationIntentV1(t)
	ops := defaultWALRotationIntentFileOpsV1()
	// Exercise the intent writer's uncertainty/retry protocol without relying
	// on host-specific directory-handle Sync behavior (notably Windows).
	ops.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	save := func(intent ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
		return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, intent, ops)
	}
	if err := save(initial); err != nil {
		t.Fatal(err)
	}
	next := initial
	next.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	next.UpdatedAt = initial.UpdatedAt.Add(time.Second)

	injected := fmt.Errorf("injected directory sync uncertainty")
	ops.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return nil, injected
	}
	got := save(next)
	if !errors.Is(got, ErrResourceRecoveryTaskConsumerWALRotationIntentDurabilityUncertainV1) ||
		!errors.Is(got, injected) {
		t.Fatalf("expected durability-uncertain result preserving cause, got %v", got)
	}

	// Rename is the visibility point. Even though directory durability was
	// uncertain, the next process must observe either the old or new complete
	// record, never a partially written JSON document.
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil {
		t.Fatalf("load after uncertain publication: %v", err)
	}
	if loaded.Phase != next.Phase || loaded.RotationID != next.RotationID {
		t.Fatalf("unexpected visible intent after uncertain publication: %+v", loaded)
	}

	// Retrying the exact transition must be idempotent and complete the
	// directory sync without regressing the already visible phase.
	ops.openDir = func(string) (walRotationIntentDirectoryV1, error) {
		return walRotationIntentTestDirectoryV1{}, nil
	}
	// An exact retry only needs to complete the directory durability barrier.
	// It must not create or rename another temp file over the visible intent.
	ops.createTemp = func(string, string) (walRotationIntentTempFileV1, error) {
		return nil, fmt.Errorf("unexpected temp-file publication during durability-only retry")
	}
	ops.rename = func(string, string) error {
		return fmt.Errorf("unexpected rename during durability-only retry")
	}
	if err := save(next); err != nil {
		t.Fatalf("retry after uncertain publication: %v", err)
	}
	reloaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Phase != ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 {
		t.Fatalf("retry regressed or lost published phase: %+v", reloaded)
	}
}

func TestWALRotationIntentV1IgnoresOrphanedTempFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(dir, ".wal-rotation.intent-orphan.tmp")
	if err := os.WriteFile(orphan, []byte(`{"phase":"committed","corrupt":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil {
		t.Fatalf("orphaned temp file affected authoritative intent load: %v", err)
	}
	if loaded.RotationID != intent.RotationID || loaded.Phase != intent.Phase {
		t.Fatalf("orphaned temp file replaced authoritative intent: %+v", loaded)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("loader unexpectedly removed orphaned temp file: %v", err)
	}
}


func TestLoadWALRotationIntentV1RejectsOversizedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".wal-rotation.intent.json")
	data := bytes.Repeat([]byte(" "), maxWALRotationIntentBytesV1+1)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(context.Background(), dir); err == nil {
		t.Fatal("loader accepted an intent larger than the configured read limit")
	}
}


func TestSaveWALRotationIntentRequiresPreparedInitialPhase(t *testing.T) {
	ctx := context.Background()
	for _, phase := range []ResourceRecoveryTaskConsumerWALRotationPhaseV1{
		ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1,
		ResourceRecoveryTaskConsumerWALRotationCommittedV1,
	} {
		t.Run(string(phase), func(t *testing.T) {
			dir := t.TempDir()
			intent := testWALRotationIntentV1(t)
			intent.Phase = phase
			if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err == nil {
				t.Fatalf("accepted %q as the first durable rotation phase", phase)
			}
			if _, err := os.Lstat(filepath.Join(dir, ".wal-rotation.intent.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid initial phase published an intent; lstat error = %v", err)
			}
		})
	}
}
