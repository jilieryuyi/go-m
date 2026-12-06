package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testWALRotationIntentV1(t *testing.T) ResourceRecoveryTaskConsumerWALRotationIntentV1 {
	t.Helper()
	dir := t.TempDir()
	data := encodeWALRecoveryFramesForTest(t, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 11, Payload: []byte("eleven")})
	sealed, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir, "active-1", "active-1.wal", data)
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	return ResourceRecoveryTaskConsumerWALRotationIntentV1{
		Version: resourceRecoveryTaskConsumerWALRotationIntentVersionV1,
		RotationID: "rotation-001", Phase: ResourceRecoveryTaskConsumerWALRotationPreparedV1,
		SourceGeneration: 4, TargetGeneration: 5, Sealed: sealed,
		NextActiveSegmentID: "active-2", NextActiveFileName: "active-2.wal",
		CreatedAt: now, UpdatedAt: now,
	}
}

func TestWALRotationIntentV1DurablePhaseProgression(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	loaded, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.RotationID != intent.RotationID || loaded.Phase != ResourceRecoveryTaskConsumerWALRotationPreparedV1 { t.Fatalf("unexpected loaded intent: %+v", loaded) }

	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = intent.CreatedAt.Add(2*time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }
	loaded, err = LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatal(err) }
	if loaded.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 { t.Fatalf("phase was not durably advanced: %s", loaded.Phase) }
}

func TestWALRotationIntentV1RejectsRegressionAndIdentityMutation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	intent := testWALRotationIntentV1(t)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, intent); err != nil { t.Fatal(err) }

	regressed := intent
	regressed.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	regressed.UpdatedAt = intent.CreatedAt.Add(time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, regressed); err != nil { t.Fatal(err) }
	regressed.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	regressed.UpdatedAt = intent.CreatedAt.Add(2*time.Second)
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, regressed); err == nil { t.Fatal("phase regression was accepted") }

	mutated := regressed
	mutated.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	mutated.NextActiveSegmentID = "forged-active"
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir, mutated); err == nil { t.Fatal("intent identity mutation was accepted") }
}

func TestWALRotationIntentV1RejectsCorruptJournal(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, ".wal-rotation.intent.json")
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil { t.Fatal(err) }
	if _, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir); err == nil { t.Fatal("corrupt intent journal was accepted") }
}
