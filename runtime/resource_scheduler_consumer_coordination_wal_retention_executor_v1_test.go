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

func TestWALRetentionExecutorV1RejectsActiveReaderLease(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
	if err != nil { t.Fatal(err) }
	defer lease.Release()

	err = RunFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, dir, "stream", store, &ResourceRecoveryTaskConsumerWALRecoveryV1{})
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALActiveReadersV1) {
		t.Fatalf("retention with active reader lease returned %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".wal-retention.lock")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("retention fence leaked after refusing active reader: %v", statErr)
	}
}

func TestWALRetentionExecutorV1CommittedIntentRetirementRetriesDirectorySync(t *testing.T) {
	dir := t.TempDir()
	intent := validWALRetentionIntentForTestV1()
	intent.Phase = ResourceRecoveryTaskConsumerWALRetentionCommittedV1
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(context.Background(), dir, intent); err != nil {
		t.Fatal(err)
	}
	intentPath := filepath.Join(dir, ".wal-retention.intent.json")
	syncErr := errors.New("injected retirement directory sync failure")
	calls := 0
	err := retireCommittedWALRetentionIntentV1(dir, func(string) error {
		calls++
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("retirement did not propagate directory sync failure: %v", err)
	}
	if _, statErr := os.Stat(intentPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("committed intent should already be unlinked: %v", statErr)
	}

	err = retireCommittedWALRetentionIntentV1(dir, func(string) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("retry after successful unlink did not complete directory sync: %v", err)
	}
	if calls != 2 {
		t.Fatalf("directory sync called %d times, want 2", calls)
	}
}
