package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ResourceRecoveryTaskConsumerWALRotationReconciliationV1 is a read-only
// classification of the durable rotation intent against the authoritative
// Manifest. It never mutates either record or any WAL segment.
type ResourceRecoveryTaskConsumerWALRotationReconciliationV1 string

const (
	ResourceRecoveryTaskConsumerWALRotationNoIntentV1 ResourceRecoveryTaskConsumerWALRotationReconciliationV1 = "no_intent"
	ResourceRecoveryTaskConsumerWALRotationBeforeManifestCommitV1 ResourceRecoveryTaskConsumerWALRotationReconciliationV1 = "before_manifest_commit"
	ResourceRecoveryTaskConsumerWALRotationManifestCommittedV1 ResourceRecoveryTaskConsumerWALRotationReconciliationV1 = "manifest_committed"
	ResourceRecoveryTaskConsumerWALRotationReconciliationConflictV1 ResourceRecoveryTaskConsumerWALRotationReconciliationV1 = "conflict"
)

var ErrResourceRecoveryTaskConsumerWALRotationReconciliationConflictV1 = errors.New("WAL rotation intent and authoritative manifest conflict")

// ResourceRecoveryTaskConsumerWALRotationReconciliationResultV1 contains the
// evidence used for classification. Manifest is the exact authoritative
// snapshot loaded during inspection; callers must not treat it as a lock.
type ResourceRecoveryTaskConsumerWALRotationReconciliationResultV1 struct {
	State ResourceRecoveryTaskConsumerWALRotationReconciliationV1
	Intent *ResourceRecoveryTaskConsumerWALRotationIntentV1
	Manifest ResourceRecoveryTaskConsumerWALManifestV1
}

// ReconcileFileResourceRecoveryTaskConsumerWALRotationV1 compares the durable
// intent with the authoritative Manifest without performing recovery actions.
// Digest binding is mandatory: an unbound legacy intent is reported as a
// conflict rather than guessed from generation numbers alone.
func ReconcileFileResourceRecoveryTaskConsumerWALRotationV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) (ResourceRecoveryTaskConsumerWALRotationReconciliationResultV1, error) {
	result := ResourceRecoveryTaskConsumerWALRotationReconciliationResultV1{}
	if ctx == nil { return result, fmt.Errorf("nil WAL rotation reconciliation context") }
	if err := ctx.Err(); err != nil { return result, err }
	if store == nil { return result, fmt.Errorf("nil WAL manifest store") }
	if directory == "" { return result, fmt.Errorf("empty WAL rotation reconciliation directory") }
	absoluteDirectory, err := filepath.Abs(directory)
	if err != nil { return result, fmt.Errorf("resolve WAL rotation reconciliation directory: %w", err) }
	if filepath.Clean(absoluteDirectory) != filepath.Clean(filepath.Dir(store.path)) {
		return result, fmt.Errorf("WAL rotation reconciliation directory must match Manifest directory")
	}
	directory = absoluteDirectory

	intent, intentErr := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory)
	if errors.Is(intentErr, os.ErrNotExist) {
		result.State = ResourceRecoveryTaskConsumerWALRotationNoIntentV1
		return result, nil
	}
	if intentErr != nil { return result, fmt.Errorf("load WAL rotation intent for reconciliation: %w", intentErr) }
	result.Intent = &intent

	loadManifest := store.Load
	if store.loadForReconciliation != nil {
		loadManifest = store.loadForReconciliation
	}
	manifest, err := loadManifest(ctx)
	if err != nil { return result, fmt.Errorf("load authoritative WAL manifest for reconciliation: %w", err) }
	result.Manifest = manifest

	conflict := func(reason string) (ResourceRecoveryTaskConsumerWALRotationReconciliationResultV1, error) {
		result.State = ResourceRecoveryTaskConsumerWALRotationReconciliationConflictV1
		return result, fmt.Errorf("%w: %s", ErrResourceRecoveryTaskConsumerWALRotationReconciliationConflictV1, reason)
	}
	if intent.SourceManifestHash == ([32]byte{}) || intent.TargetManifestHash == ([32]byte{}) {
		return conflict("intent is not bound to source and target Manifest digests")
	}
	digest, err := WALManifestDigestV1(manifest)
	if err != nil { return result, fmt.Errorf("digest authoritative WAL manifest for reconciliation: %w", err) }

	if manifest.Generation == intent.SourceGeneration && digest == intent.SourceManifestHash {
		if intent.Phase == ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
			return conflict("intent says committed while the source Manifest is still authoritative")
		}
		result.State = ResourceRecoveryTaskConsumerWALRotationBeforeManifestCommitV1
		return result, nil
	}
	if manifest.Generation == intent.TargetGeneration && digest == intent.TargetManifestHash {
		if intent.Phase == ResourceRecoveryTaskConsumerWALRotationPreparedV1 {
			return conflict("target Manifest is installed but intent never durably reached active_created")
		}
		if manifest.ActiveSegmentID != intent.NextActiveSegmentID ||
			manifest.ActiveFileName != intent.NextActiveFileName ||
			len(manifest.Segments) == 0 ||
			!equalResourceRecoveryTaskConsumerWALSegmentV1(manifest.Segments[len(manifest.Segments)-1], intent.Sealed) {
			return conflict("target Manifest does not contain the exact sealed and active segment identities")
		}
		result.State = ResourceRecoveryTaskConsumerWALRotationManifestCommittedV1
		return result, nil
	}
	return conflict(fmt.Sprintf("Manifest generation %d matches neither bound source generation %d nor target generation %d", manifest.Generation, intent.SourceGeneration, intent.TargetGeneration))
}
