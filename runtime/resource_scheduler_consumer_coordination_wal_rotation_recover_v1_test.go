package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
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
