package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1 = errors.New("WAL rotation recovery requires operator reconciliation")
	ErrResourceRecoveryTaskConsumerWALRotationRecoveryReadersActiveV1 = errors.New("WAL rotation recovery refused while readers are active")
)

// RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1 performs only the
// unambiguous post-commit recovery action. Pre-commit states are deliberately
// left untouched: the replacement active file may have external observers,
// and deleting it without a stronger ownership proof would be unsafe.
//
// The caller must already have stopped and joined WAL writers. This function
// additionally acquires the same retention, reader, and rotation fences used
// by the normal lifecycle mutation path.
func RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) (retErr error) {
	if ctx == nil { return fmt.Errorf("nil WAL rotation recovery context") }
	if err := ctx.Err(); err != nil { return err }
	if store == nil { return fmt.Errorf("nil WAL manifest store") }
	if directory == "" { return fmt.Errorf("empty WAL rotation recovery directory") }
	if err := os.MkdirAll(directory, 0700); err != nil { return fmt.Errorf("create WAL rotation recovery directory: %w", err) }
	absoluteDirectory, err := filepath.Abs(directory)
	if err != nil { return fmt.Errorf("resolve WAL rotation recovery directory: %w", err) }
	if filepath.Clean(absoluteDirectory) != filepath.Clean(filepath.Dir(store.path)) {
		return fmt.Errorf("WAL rotation recovery directory must match manifest directory")
	}
	directory = absoluteDirectory

	retentionFence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(directory)
	if err != nil { return fmt.Errorf("acquire WAL retention fence for recovery: %w", err) }
	defer func() { if releaseErr := retentionFence.release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release WAL retention fence after recovery: %w", releaseErr)) } }()

	readerGate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(directory)
	if err != nil { return fmt.Errorf("acquire WAL lifecycle reader gate for recovery: %w", err) }
	defer func() { if releaseErr := readerGate.Release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release WAL reader gate after recovery: %w", releaseErr)) } }()
	readers, err := readerGate.ReaderCount()
	if err != nil { return fmt.Errorf("count WAL readers before recovery: %w", err) }
	if readers != 0 { return fmt.Errorf("%w: %d", ErrResourceRecoveryTaskConsumerWALRotationRecoveryReadersActiveV1, readers) }

	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(filepath.Join(directory, ".wal-rotation.lock"))
	if err != nil { return fmt.Errorf("acquire WAL rotation recovery lock: %w", err) }
	defer func() { if releaseErr := lock.release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release WAL rotation lock after recovery: %w", releaseErr)) } }()

	if err := ctx.Err(); err != nil { return err }
	state, err := ReconcileFileResourceRecoveryTaskConsumerWALRotationV1(ctx, directory, store)
	if err != nil { return err }
	switch state.State {
	case ResourceRecoveryTaskConsumerWALRotationNoIntentV1:
		return nil
	case ResourceRecoveryTaskConsumerWALRotationBeforeManifestCommitV1:
		return fmt.Errorf("%w: rotation %q is still before Manifest commit; intent and files were preserved", ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1, state.Intent.RotationID)
	case ResourceRecoveryTaskConsumerWALRotationManifestCommittedV1:
		// Continue below.
	default:
		return fmt.Errorf("%w: unsupported reconciliation state %q", ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1, state.State)
	}
	intent := *state.Intent
	// The reader gate is already held, so the lease-acquiring verifier would
	// fail against this caller's own O_EXCL gate file.
	if err := VerifyResourceRecoveryTaskConsumerWALSegmentWhileFencedV1(directory, intent.Sealed); err != nil {
		return fmt.Errorf("%w: verify sealed segment before retirement: %w", ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1, err)
	}
	activePath := filepath.Join(directory, intent.NextActiveFileName)
	active, _, err := openVerifiedRegularWALFileV1(activePath, "replacement active WAL segment")
	if err != nil { return fmt.Errorf("%w: verify replacement active segment: %w", ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1, err) }
	if err := active.Close(); err != nil { return fmt.Errorf("close replacement active WAL segment after verification: %w", err) }
	if intent.ActiveCreationToken != "" {
		if err := verifyWALRotationIntentOwnershipOrCompletedCleanupV1(ctx, directory, intent); err != nil {
			return fmt.Errorf("%w: verify replacement active ownership proof or completed cleanup: %w", ErrResourceRecoveryTaskConsumerWALRotationRecoveryNeedsOperatorV1, err)
		}
	}

	if intent.Phase == ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 {
		intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
		intent.UpdatedAt = nextWALRotationIntentUpdatedAtV1(intent.UpdatedAt, time.Now())
		if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory, intent); err != nil {
			return fmt.Errorf("finalize committed WAL rotation intent: %w", err)
		}
	}
	if err := ClearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory, store); err != nil {
		return fmt.Errorf("retire recovered committed WAL rotation intent: %w", err)
	}
	return nil
}


// RecoverFileResourceRecoveryTaskConsumerWALRotationAndCleanupV1 performs
// startup reconciliation and then replays any durable ownership cleanup.
// Existing cleanup is processed first so a committed intent can recognize a
// SidecarRemoved tombstone after a crash; cleanup created while retiring that
// intent is processed again after rotation recovery returns.
func RecoverFileResourceRecoveryTaskConsumerWALRotationAndCleanupV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) error {
	if ctx == nil { return fmt.Errorf("nil WAL rotation startup recovery context") }
	if err := ctx.Err(); err != nil { return err }
	if store == nil { return fmt.Errorf("nil WAL manifest store") }
	if directory == "" { return fmt.Errorf("empty WAL rotation startup recovery directory") }
	absolute, err := filepath.Abs(directory)
	if err != nil { return fmt.Errorf("resolve WAL rotation startup recovery directory: %w", err) }
	if filepath.Clean(absolute) != filepath.Clean(filepath.Dir(store.path)) {
		return fmt.Errorf("WAL rotation startup recovery directory must match Manifest directory")
	}

	runPendingCleanup := func() error {
		_, loadErr := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, absolute)
		if loadErr != nil {
			if errors.Is(loadErr, os.ErrNotExist) { return nil }
			return fmt.Errorf("inspect pending WAL rotation cleanup before startup recovery: %w", loadErr)
		}
		if err := RunFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, absolute, store); err != nil {
			return fmt.Errorf("replay pending WAL rotation ownership cleanup: %w", err)
		}
		return nil
	}

	if err := runPendingCleanup(); err != nil { return err }
	if err := RecoverFileResourceRecoveryTaskConsumerWALRotationWithLifecycleFencesV1(ctx, absolute, store); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil { return err }
	if err := runPendingCleanup(); err != nil { return err }
	return nil
}
