package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

// A target-generation Manifest is already authoritative, but recovery must
// still verify the replacement active file's ownership proof before it
// finalizes the durable rotation intent.
func TestRecoverFileWALRotationV1RejectsTargetManifestWithoutOwnershipProof(t *testing.T) {
	ctx, dir, store, intent := prepareInterruptedWALRotationV1(t, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, true)
	source, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	target := source
	target.Generation = intent.TargetGeneration
	target.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), source.Segments...), intent.Sealed)
	target.ActiveSegmentID = intent.NextActiveSegmentID
	target.ActiveFileName = intent.NextActiveFileName
	target.ActiveFirstSequence = intent.Sealed.LastSequence + 1
	if err := store.CompareAndSwap(ctx, intent.SourceGeneration, target); err != nil { t.Fatalf("publish target fixture: %v", err) }

	ownerPath, err := walActiveCreationOwnerPathV1(dir, intent.NextActiveFileName)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(ownerPath); err != nil { t.Fatalf("remove ownership proof fixture: %v", err) }

	before, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALRotationV1(ctx, store, dir); err == nil {
		t.Fatal("recovery finalized a target Manifest without its token-bound ownership proof")
	}
	after, err := store.Load(ctx)
	if err != nil { t.Fatal(err) }
	if !EqualWALManifestBytes(after, before) { t.Fatal("failed ownership validation changed the already-published target Manifest") }
	persistedIntent, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, dir)
	if err != nil { t.Fatalf("ownership failure removed the durable rotation intent: %v", err) }
	if persistedIntent.Phase != ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 { t.Fatalf("ownership failure advanced intent phase to %q", persistedIntent.Phase) }
	if _, err := os.Lstat(filepath.Join(dir, intent.NextActiveFileName)); err != nil { t.Fatalf("ownership failure unexpectedly removed replacement active file: %v", err) }
}
