package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CompareAndSwapRetention publishes a prefix-pruned manifest through a
// separate, proof-bound path. The caller MUST hold the directory's durable
// retention fence for the entire proof/revalidation/intent/cleanup transaction.
// This method verifies that the supplied immutable proof identity matches the
// durable intent, verifies the fence marker exists, then performs the same
// cross-instance manifest lock and atomic generation CAS as ordinary writes.
// It deliberately does not remove files.
// validateWALRetentionAnchorProofBindingV1 keeps the immutable Anchor bound
// to the exact WAL file identity and prefix digest established by verification.
// Legacy intents without an Anchor remain supported.
func validateWALRetentionAnchorProofBindingV1(
	anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
	proof ResourceRecoveryTaskConsumerWALRetentionProofV1,
) error {
	if anchor.Version == 0 {
		return nil
	}
	if anchor.WALPrefixHash != proof.WALPrefixHash ||
		anchor.WALInstanceID != proof.WALInstanceID ||
		anchor.WALPath != proof.WALPath {
		return fmt.Errorf("WAL retention Anchor does not match the verified proof file identity and prefix digest")
	}
	return nil
}

func (s *FileResourceRecoveryTaskConsumerWALManifestStoreV1) CompareAndSwapRetention(
	ctx context.Context,
	expectedGeneration uint64,
	next ResourceRecoveryTaskConsumerWALManifestV1,
	intent ResourceRecoveryTaskConsumerWALRetentionIntentV1,
	proof ResourceRecoveryTaskConsumerWALRetentionProofV1,
) (retErr error) {
	if s == nil {
		return fmt.Errorf("nil WAL manifest store")
	}
	if ctx == nil {
		return fmt.Errorf("nil WAL retention manifest context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
		return fmt.Errorf("validate WAL retention intent: %w", err)
	}
	if intent.Phase != ResourceRecoveryTaskConsumerWALRetentionPreparedV1 {
		return fmt.Errorf("WAL retention CAS requires Prepared intent")
	}
	if proof.StreamID != intent.StreamID ||
		proof.ThroughSequence != intent.CheckpointThroughSequence ||
		proof.CheckpointRevision != intent.CheckpointRevision ||
		proof.SnapshotRevision != intent.SnapshotRevision ||
		proof.ProofHash == ([32]byte{}) ||
		proof.ProofHash != intent.ProofHash {
		return fmt.Errorf("WAL retention proof does not match immutable intent evidence")
	}
	// Re-bind the persisted Anchor to the exact verified WAL proof before
	// acquiring locks or touching the manifest.
	if err := validateWALRetentionAnchorProofBindingV1(intent.Anchor, proof); err != nil {
		return err
	}
	var selectedFrames uint64
	for _, segment := range intent.Segments {
		if ^uint64(0)-selectedFrames < segment.FrameCount {
			return fmt.Errorf("WAL retention selected frame count overflow")
		}
		selectedFrames += segment.FrameCount
	}
	if proof.VerifiedFrames < selectedFrames {
		return fmt.Errorf("WAL retention proof verifies %d frames, fewer than selected prefix %d", proof.VerifiedFrames, selectedFrames)
	}
	if expectedGeneration != intent.SourceManifestGeneration {
		return fmt.Errorf("WAL retention expected generation does not match intent source")
	}
	if next.Generation != intent.TargetManifestGeneration {
		return fmt.Errorf("WAL retention target generation does not match intent")
	}
	directory := filepath.Dir(s.path)
	if info, err := os.Stat(filepath.Join(directory, ".wal-retention.lock")); err != nil {
		return fmt.Errorf("WAL retention fence is not held: %w", err)
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("WAL retention fence marker is not a regular lock file")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := s.acquireLock(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if releaseErr := lock(); releaseErr != nil {
			retErr = errors.Join(retErr, releaseErr)
		}
	}()
	current, err := s.loadUnlocked()
	if err != nil {
		return err
	}
	if current.Generation != expectedGeneration {
		return fmt.Errorf("%w: expected %d, found %d", ErrResourceRecoveryTaskConsumerWALManifestConflict, expectedGeneration, current.Generation)
	}
	if expectedGeneration == ^uint64(0) {
		return fmt.Errorf("WAL manifest generation exhausted")
	}
	if next.Generation != expectedGeneration+1 {
		return fmt.Errorf("next WAL manifest generation must be %d", expectedGeneration+1)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionManifestTransitionV1(current, next, intent); err != nil {
		return fmt.Errorf("validate authorized WAL retention transition: %w", err)
	}
	if intent.SourceManifestHash != ([32]byte{}) {
		sourceHash, err := WALManifestDigestV1(current)
		if err != nil { return err }
		targetHash, err := WALManifestDigestV1(next)
		if err != nil { return err }
		if sourceHash != intent.SourceManifestHash {
			return fmt.Errorf("current WAL Manifest digest does not match Prepared intent source")
		}
		if targetHash != intent.TargetManifestHash {
			return fmt.Errorf("next WAL Manifest digest does not match Prepared intent target")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.persist == nil {
		return fmt.Errorf("WAL manifest persistence operation is not configured")
	}
	return s.persist(next)
}
