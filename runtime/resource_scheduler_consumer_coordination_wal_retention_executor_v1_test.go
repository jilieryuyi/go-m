package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWALRetentionExecutorV1RejectsMissingConfiguration(t *testing.T) {
	ctx := context.Background()
	if err := RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, t.TempDir(), "stream", nil, nil); err == nil {
		t.Fatal("executor accepted missing dependencies")
	}
	if err := RunFileResourceRecoveryTaskConsumerWALRetentionV1(nil, t.TempDir(), "stream", nil, nil); err == nil {
		t.Fatal("executor accepted nil context")
	}
}

func TestWALRetentionExecutorV1RejectsPreparedIntentWithoutManifestPublication(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir,"manifest.json"))
	if err != nil { t.Fatal(err) }
	intent := validWALRetentionIntentForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx,dir,intent); err != nil { t.Fatal(err) }
	err = RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx,dir,intent.StreamID,store,nil)
	if err == nil { t.Fatal("executor silently overwrote unfinished Prepared intent") }
	got, loadErr := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx,dir)
	if loadErr != nil { t.Fatal(loadErr) }
	if got.RetentionID != intent.RetentionID || got.Phase != ResourceRecoveryTaskConsumerWALRetentionPreparedV1 {
		t.Fatalf("Prepared intent mutated during refusal: %+v",got)
	}
	if _, statErr := os.Stat(filepath.Join(dir,".wal-retention.lock")); !errors.Is(statErr,os.ErrNotExist) {
		t.Fatalf("retention fence leaked: %v",statErr)
	}
}
