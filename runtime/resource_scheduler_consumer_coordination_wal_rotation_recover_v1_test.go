package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWALRotationRecoveryV1LeavesPreCommitEvidenceUntouched(t *testing.T) {
	ctx:=context.Background()
	dir:=t.TempDir()
	store,intent,_,_:=prepareWALRotationReconciliationFixtureV1(t,dir)
	intentPath:=filepath.Join(dir,".wal-rotation.intent.json")
	before,err:=os.ReadFile(intentPath); if err!=nil { t.Fatal(err) }
	err=RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(ctx,dir,store)
	if !errors.Is(err,ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1) {
		t.Fatalf("pre-commit state did not require operator reconciliation: %v",err)
	}
	after,err:=os.ReadFile(intentPath); if err!=nil { t.Fatalf("intent was removed: %v",err) }
	if string(before)!=string(after) { t.Fatal("pre-commit recovery modified durable intent") }
	manifest,err:=store.Load(ctx); if err!=nil { t.Fatal(err) }
	if manifest.Generation!=intent.SourceGeneration { t.Fatalf("pre-commit recovery mutated manifest generation: %d",manifest.Generation) }
}

func TestWALRotationRecoveryV1NoIntentIsIdempotent(t *testing.T) {
	ctx:=context.Background()
	dir:=t.TempDir()
	store,err:=OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"wal.manifest.json"))
	if err!=nil { t.Fatal(err) }
	for i:=0;i<2;i++ {
		if err:=RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(ctx,dir,store); err!=nil { t.Fatalf("recovery attempt %d: %v",i,err) }
	}
}

func TestWALRotationRecoveryV1RejectsCanceledContext(t *testing.T) {
	dir:=t.TempDir()
	store,err:=OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"wal.manifest.json"))
	if err!=nil { t.Fatal(err) }
	ctx,cancel:=context.WithCancel(context.Background()); cancel()
	if err:=RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(ctx,dir,store); !errors.Is(err,context.Canceled) {
		t.Fatalf("canceled context was not preserved: %v",err)
	}
}


func TestWALRotationRecoveryV1FinalizesCommittedIntentAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, _, target := prepareWALRotationReconciliationFixtureV1(t, dir)
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.NextActiveSegmentID, intent.NextActiveFileName); err != nil {
		t.Fatal(err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(ctx, intent.SourceGeneration, target); err != nil {
		t.Fatal(err)
	}

	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(ctx, dir, store); err != nil {
		t.Fatalf("first recovery failed: %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("committed intent was not retired: %v", err)
	}
	persisted, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !EqualWALManifestBytes(target, persisted) {
		t.Fatalf("recovery changed authoritative Manifest: got=%+v want=%+v", persisted, target)
	}
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.Sealed); err != nil {
		t.Fatalf("recovery damaged sealed segment: %v", err)
	}
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(ctx, dir, store); err != nil {
		t.Fatalf("second recovery was not idempotent: %v", err)
	}
}

func TestWALRotationRecoveryV1PreservesIntentWhenSealedSegmentIsCorrupt(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, _, target := prepareWALRotationReconciliationFixtureV1(t, dir)
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(dir, intent.NextActiveSegmentID, intent.NextActiveFileName); err != nil {
		t.Fatal(err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(ctx, intent.SourceGeneration, target); err != nil {
		t.Fatal(err)
	}
	sealedPath := filepath.Join(dir, intent.Sealed.FileName)
	if err := os.WriteFile(sealedPath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(ctx, dir, store); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1) {
		t.Fatalf("corrupt sealed segment was not rejected conservatively: %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("failed recovery removed durable intent: %v", err)
	}
}

func TestWALRotationRecoveryV1PreservesIntentWhenReplacementActiveIsMissing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, _, target := prepareWALRotationReconciliationFixtureV1(t, dir)
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(ctx, intent.SourceGeneration, target); err != nil {
		t.Fatal(err)
	}
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(ctx, dir, store); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1) {
		t.Fatalf("missing replacement active file was not rejected: %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err != nil {
		t.Fatalf("failed recovery removed durable intent: %v", err)
	}
}

func TestWALRotationStartupRecoveryV1RetiresIntentThenRunsCleanup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationAndCleanupV1(ctx, dir, store); err != nil {
		t.Fatalf("startup recovery failed: %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("committed intent was not retired: %v", err)
	}
	if _, err := os.Lstat(ownerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("startup recovery did not remove ownership sidecar: %v", err)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("cleanup phase=%q", record.Phase)
	}
	got, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(got, manifest) { t.Fatal("startup recovery changed the committed Manifest") }
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationAndCleanupV1(ctx, dir, store); err != nil {
		t.Fatalf("second startup recovery was not idempotent: %v", err)
	}
}

func TestWALRotationStartupRecoveryV1ReplaysExistingTombstoneBeforeIntentCheck(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatal(err) }
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationAndCleanupV1(ctx, dir, store); err != nil {
		t.Fatalf("startup recovery did not replay Prepared tombstone before intent reconciliation: %v", err)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("cleanup phase=%q", record.Phase)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("intent was not retired after cleanup replay: %v", err)
	}
}

func TestWALRotationStartupRecoveryV1HandlesTombstoneWithoutIntent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	intentPath := filepath.Join(dir, ".wal-rotation.intent.json")
	if err := os.Remove(intentPath); err != nil { t.Fatal(err) }
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationAndCleanupV1(ctx, dir, store); err != nil {
		t.Fatalf("startup recovery rejected standalone cleanup tombstone: %v", err)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("cleanup phase=%q", record.Phase)
	}
	if _, err := os.Lstat(walRotationCleanupRecordPathV1(dir)); err != nil {
		t.Fatalf("startup recovery retired cleanup evidence prematurely: %v", err)
	}
}

func TestWALRotationStartupRecoveryV1RejectsReappearedSidecarWithIntent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)
	if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, dir, intent, manifest); err != nil { t.Fatal(err) }
	if err := RunFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, store); err != nil { t.Fatal(err) }
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(ownerPath, []byte(intent.ActiveCreationToken+"\\n"), 0600); err != nil { t.Fatal(err) }
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationAndCleanupV1(ctx, dir, store); err == nil {
		t.Fatal("startup recovery accepted a reappeared ownership sidecar")
	}
	if _, err := os.Stat(ownerPath); err != nil { t.Fatalf("reappeared sidecar was removed: %v", err) }
}

func TestWALRotationStartupRecoveryV1FinishesIntentAfterCleanupTombstoneSidecarRemoved(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, intent, manifest := committedTokenBoundRotationForCleanupTestV1(t, dir)

	// Persist the cleanup tombstone, then simulate failure to unlink the
	// committed intent. The tombstone is now the durable ownership proof.
	unlinkErr := errors.New("injected committed intent unlink failure")
	ops := defaultWALRotationIntentFileOpsV1()
	ops.remove = func(string) error { return unlinkErr }
	if err := clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, dir, store, ops); !errors.Is(err, unlinkErr) {
		t.Fatalf("expected injected intent unlink failure, got %v", err)
	}

	// Finish sidecar removal while retaining the committed intent, matching
	// the crash/retry boundary startup recovery must be able to reconcile.
	if err := RunFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, store); err != nil {
		t.Fatal(err)
	}
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil || record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("cleanup did not reach SidecarRemoved: record=%+v err=%v", record, err)
	}
	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if _, err := os.Lstat(ownerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ownership sidecar still exists after cleanup: %v", err)
	}

	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationAndCleanupV1(ctx, dir, store); err != nil {
		t.Fatalf("startup recovery failed to retire surviving committed intent: %v", err)
	}
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("committed intent survived startup recovery: %v", err)
	}
	record, err = LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil || record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		t.Fatalf("startup recovery lost completed cleanup proof: record=%+v err=%v", record, err)
	}
	after, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(after, manifest) {
		t.Fatal("startup recovery changed the authoritative Manifest")
	}
}
