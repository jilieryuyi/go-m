package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestWALRetentionPreparedPublicationEvidenceV1ChecksCheckpointBoundary(t *testing.T) {
	intent := validWALRetentionIntentForTestV1()
	now := time.Now().UTC()
	remaining := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "remaining", FileName: "remaining.wal", FirstSequence: 7, LastSequence: 8,
		FrameCount: 2, ByteSize: 64, SHA256: [32]byte{7}, SealedAt: now,
	}
	valid := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: intent.TargetManifestGeneration,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{remaining},
		ActiveSegmentID: "active", ActiveFileName: "active.wal", ActiveFirstSequence: 9,
	}
	if err := validatePreparedWALRetentionPublicationV1(valid, intent); err != nil {
		t.Fatalf("valid target publication rejected: %v", err)
	}

	tests := []struct {
		name string
		mutate func(*ResourceRecoveryTaskConsumerWALManifestV1)
	}{
		{"selected segment still referenced", func(m *ResourceRecoveryTaskConsumerWALManifestV1) {
			m.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1{intent.Segments[0]}, m.Segments...)
		}},
		{"checkpoint-covered segment remains", func(m *ResourceRecoveryTaskConsumerWALManifestV1) {
			covered := remaining
			covered.ID, covered.FileName = "covered", "covered.wal"
			covered.FirstSequence, covered.LastSequence, covered.FrameCount = 5, 6, 2
			m.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{covered}
			m.ActiveFirstSequence = 7
		}},
		{"active segment overlaps checkpoint", func(m *ResourceRecoveryTaskConsumerWALManifestV1) {
			m.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{}
			m.ActiveFirstSequence = intent.CheckpointThroughSequence
		}},
		{"wrong generation", func(m *ResourceRecoveryTaskConsumerWALManifestV1) {
			m.Generation++
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candidate := valid
			candidate.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), valid.Segments...)
			tt.mutate(&candidate)
			if err := validatePreparedWALRetentionPublicationV1(candidate, intent); err == nil {
				t.Fatal("invalid publication evidence was accepted")
			}
		})
	}
}

 
func TestWALRetentionPreparedPublicationEvidenceV1RequiresExactTargetDigest(t *testing.T) {
	intent := validWALRetentionIntentForTestV1()
	now := time.Now().UTC()
	remaining := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: "remaining-digest", FileName: "remaining-digest.wal", FirstSequence: 7, LastSequence: 8,
		FrameCount: 2, ByteSize: 64, SHA256: [32]byte{7}, SealedAt: now,
	}
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation: intent.TargetManifestGeneration,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{remaining},
		ActiveSegmentID: "active-digest", ActiveFileName: "active-digest.wal", ActiveFirstSequence: 9,
	}
	digest, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	intent.SourceManifestHash = [32]byte{1}
	intent.TargetManifestHash = digest
	if err := validatePreparedWALRetentionPublicationV1(manifest, intent); err != nil {
		t.Fatalf("matching target digest rejected: %v", err)
	}
	intent.TargetManifestHash[0] ^= 0xff
	if err := validatePreparedWALRetentionPublicationV1(manifest, intent); err == nil {
		t.Fatal("recovery accepted target Manifest with mismatched digest")
	}
}

func TestWALManifestDigestV1IsDeterministicAndContentSensitive(t *testing.T) {
	manifest, _ := retentionManifestForTransitionTestV1()
	first, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	second, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	if first != second { t.Fatal("identical manifests produced different digests") }
	manifest.ActiveFirstSequence++
	changed, err := WALManifestDigestV1(manifest)
	if err != nil { t.Fatal(err) }
	if changed == first { t.Fatal("manifest digest ignored a content change") }
}
