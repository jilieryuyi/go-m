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
	err=RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx,dir,store)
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
		if err:=RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx,dir,store); err!=nil { t.Fatalf("recovery attempt %d: %v",i,err) }
	}
}

func TestWALRotationRecoveryV1RejectsCanceledContext(t *testing.T) {
	dir:=t.TempDir()
	store,err:=OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"wal.manifest.json"))
	if err!=nil { t.Fatal(err) }
	ctx,cancel:=context.WithCancel(context.Background()); cancel()
	if err:=RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx,dir,store); !errors.Is(err,context.Canceled) {
		t.Fatalf("canceled context was not preserved: %v",err)
	}
}
