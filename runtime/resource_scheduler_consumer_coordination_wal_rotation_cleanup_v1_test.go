package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func validWALRotationCleanupRecordForTestV1() ResourceRecoveryTaskConsumerWALRotationCleanupV1 {
	return ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: "rotation-cleanup-1",
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1,
		TargetGeneration: 9,
		ActiveFileName: "active-9.wal",
		ActiveCreationToken: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		TargetManifestHash: [32]byte{1, 2, 3},
	}
}

func TestWALRotationCleanupRecordV1RoundTripAndMonotonicPhase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	record := validWALRotationCleanupRecordForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err != nil { t.Fatal(err) }
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded != record { t.Fatalf("round-trip mismatch: got=%+v want=%+v", loaded, record) }
	record.Phase = ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err != nil { t.Fatal(err) }
	loaded, err = LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 { t.Fatalf("phase not advanced: %q", loaded.Phase) }
}

func TestWALRotationCleanupRecordV1RejectsIdentityMutationAndPhaseRegression(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	record := validWALRotationCleanupRecordForTestV1()
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err != nil { t.Fatal(err) }
	changed := record
	changed.ActiveFileName = "other.wal"
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, changed); err == nil { t.Fatal("accepted cleanup identity mutation") }
	advanced := record
	advanced.Phase = ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, advanced); err != nil { t.Fatal(err) }
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err == nil { t.Fatal("accepted cleanup phase regression") }
}

func TestWALRotationCleanupRecordV1RejectsUnsafeOrAmbiguousInput(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	record := validWALRotationCleanupRecordForTestV1()
	record.ActiveFileName = "../active.wal"
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err == nil { t.Fatal("accepted path traversal") }
	record = validWALRotationCleanupRecordForTestV1()
	record.TargetManifestHash = [32]byte{}
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, record); err == nil { t.Fatal("accepted missing target manifest digest") }
	if err := os.WriteFile(walRotationCleanupRecordPathV1(dir), []byte("{\"version\":1,\"version\":1}"), 0600); err != nil { t.Fatal(err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir); err == nil { t.Fatal("accepted duplicate JSON keys") }
	if _, err := os.Stat(filepath.Join(dir, ".wal-rotation.cleanup.json")); err != nil { t.Fatal(err) }
}

func TestWALRotationCleanupRecordV1HonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir := t.TempDir()
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, dir, validWALRotationCleanupRecordForTestV1()); err == nil {
		t.Fatal("published cleanup record with canceled context")
	}
	if _, err := os.Stat(walRotationCleanupRecordPathV1(dir)); !os.IsNotExist(err) {
		t.Fatalf("canceled save left a published cleanup record: %v", err)
	}
}
