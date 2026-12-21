package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// RecoverFileResourceRecoveryTaskConsumerWALRotationV1 resumes one interrupted
// rotation from its durable intent. It never deletes files. Ambiguous
// Prepared-phase replacement files are rejected rather than adopted.
type walRotationRecoveryOpsV1 struct {
	saveIntent func(context.Context, string, ResourceRecoveryTaskConsumerWALRotationIntentV1) error
}

func defaultWALRotationRecoveryOpsV1() walRotationRecoveryOpsV1 {
	return walRotationRecoveryOpsV1{saveIntent: SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1}
}

// RecoverFileResourceRecoveryTaskConsumerWALRotationV1 resumes one interrupted
// rotation from its durable intent. It never deletes files. Ambiguous
// Prepared-phase replacement files are rejected rather than adopted.
func RecoverFileResourceRecoveryTaskConsumerWALRotationV1(
	ctx context.Context,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	directory string,
) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
	return recoverFileResourceRecoveryTaskConsumerWALRotationWithOpsV1(ctx, store, directory, defaultWALRotationRecoveryOpsV1())
}

func recoverFileResourceRecoveryTaskConsumerWALRotationWithOpsV1(
	ctx context.Context,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	directory string,
	ops walRotationRecoveryOpsV1,
) (result ResourceRecoveryTaskConsumerWALManifestV1, retErr error) {
	if ops.saveIntent == nil { return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("WAL rotation recovery operations are incomplete") }
	var zero ResourceRecoveryTaskConsumerWALManifestV1
	if ctx == nil { return zero, fmt.Errorf("nil WAL rotation recovery context") }
	if err := ctx.Err(); err != nil { return zero, err }
	if store == nil { return zero, fmt.Errorf("nil WAL manifest store") }
	if directory == "" { return zero, fmt.Errorf("empty WAL rotation recovery directory") }
	absolute, err := filepath.Abs(directory)
	if err != nil { return zero, fmt.Errorf("resolve WAL rotation recovery directory: %w", err) }
	if filepath.Clean(absolute) != filepath.Clean(filepath.Dir(store.path)) {
		return zero, fmt.Errorf("WAL rotation recovery directory must match manifest directory")
	}
	directory = absolute

	// Serialize recovery with retention before taking the rotation lock. This
	// establishes one lock order for both operations and prevents recovery
	// from opening or reconciling files while a future GC publishes deletion.
	retentionFence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(directory)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return zero, fmt.Errorf("WAL retention is in progress; rotation recovery refused: %w", err) }
		return zero, fmt.Errorf("acquire WAL retention fence for rotation recovery: %w", err)
	}
	defer func() { if releaseErr := retentionFence.release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release WAL retention fence after rotation recovery: %w", releaseErr)); result = zero } }()

	readerGate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(directory)
	if err != nil { return zero, fmt.Errorf("acquire WAL lifecycle reader gate: %w", err) }
	defer func() {
		if releaseErr := readerGate.Release(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL lifecycle reader gate: %w", releaseErr))
			result = zero
		}
	}()
	readerCount, err := readerGate.ReaderCount()
	if err != nil { return zero, fmt.Errorf("count WAL readers before lifecycle mutation: %w", err) }
	if readerCount > 0 { return zero, fmt.Errorf("%w: %d", ErrResourceRecoveryTaskConsumerWALActiveReadersV1, readerCount) }

	// A leftover lock is intentionally not stolen: its owner may still be
	// alive. Operators must establish that it is stale before removing it.
	rotationLockPath := filepath.Join(directory, ".wal-rotation.lock")
	rotationLock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(rotationLockPath)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return zero, fmt.Errorf("WAL rotation lock exists; recovery will not steal it: %w", err) }
		return zero, fmt.Errorf("acquire durable WAL rotation recovery lock: %w", err)
	}
	defer func() { if releaseErr := rotationLock.release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release WAL recovery lock: %w", releaseErr)); result = zero } }()

	intent, err := LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory)
	if errors.Is(err, os.ErrNotExist) { return zero, fmt.Errorf("no interrupted WAL rotation intent exists") }
	if err != nil { return zero, err }
	manifest, err := store.Load(ctx)
	if err != nil { return zero, fmt.Errorf("load WAL manifest for rotation recovery: %w", err) }
	if intent.SourceManifestHash != ([32]byte{}) {
		var actual [32]byte
		switch manifest.Generation {
		case intent.SourceGeneration:
			actual, err = WALManifestDigestV1(manifest)
			if err != nil { return zero, fmt.Errorf("digest source WAL manifest during rotation recovery: %w", err) }
			if actual != intent.SourceManifestHash {
				return zero, fmt.Errorf("source WAL manifest digest differs from durable rotation intent")
			}
		case intent.TargetGeneration:
			actual, err = WALManifestDigestV1(manifest)
			if err != nil { return zero, fmt.Errorf("digest target WAL manifest during rotation recovery: %w", err) }
			if actual != intent.TargetManifestHash {
				return zero, fmt.Errorf("target WAL manifest digest differs from durable rotation intent")
			}
		default:
			return zero, fmt.Errorf("WAL manifest generation %d is outside digest-bound rotation intent", manifest.Generation)
		}
	}

	sealedBytes, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(directory, intent.Sealed)
	if err != nil { return zero, fmt.Errorf("verify sealed bytes recorded by WAL rotation intent: %w", err) }
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(sealedBytes)
	if err != nil || consumed != len(sealedBytes) || len(frames) == 0 {
		if err == nil { err = fmt.Errorf("sealed frame stream is empty or incomplete") }
		return zero, fmt.Errorf("validate intent sealed WAL frames: %w", err)
	}
	if uint64(len(frames)) != intent.Sealed.FrameCount || frames[0].Sequence != intent.Sealed.FirstSequence ||
		frames[len(frames)-1].Sequence != intent.Sealed.LastSequence {
		return zero, fmt.Errorf("sealed WAL frame range does not match durable rotation intent")
	}

	if manifest.Generation == intent.TargetGeneration {
		// The target manifest can only be published after the replacement
		// active segment has been durably recorded as created. A Prepared
		// intent paired with the target generation is therefore impossible
		// under the rotation protocol and must not be silently normalized.
		if intent.Phase == ResourceRecoveryTaskConsumerWALRotationPreparedV1 {
			return zero, fmt.Errorf("target manifest conflicts with Prepared WAL rotation intent")
		}
		if !walManifestMatchesRotationIntentTargetV1(manifest, intent) {
			return zero, fmt.Errorf("manifest reached target generation but does not match WAL rotation intent")
		}
		activePath := filepath.Join(directory, intent.NextActiveFileName)
		activeFile, _, openErr := openVerifiedRegularWALFileV1(activePath, "committed replacement active WAL")
		if openErr != nil { return zero, openErr }
		if closeErr := activeFile.Close(); closeErr != nil {
			return zero, fmt.Errorf("close committed replacement active WAL: %w", closeErr)
		}
		if intent.ActiveCreationToken != "" {
			if ownerErr := verifyWALActiveCreationOwnerV1(directory, intent.NextActiveFileName, intent.ActiveCreationToken); ownerErr != nil {
				return zero, fmt.Errorf("committed replacement active ownership proof failed: %w", ownerErr)
			}
		}
		if intent.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
			intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
			intent.UpdatedAt = nextWALRotationIntentUpdatedAtV1(intent.UpdatedAt, time.Now())
			if err := ops.saveIntent(ctx, directory, intent); err != nil {
				return zero, fmt.Errorf("manifest is committed but intent recovery finalization failed: %w", err)
			}
		}
		return manifest, nil
	}
	if manifest.Generation != intent.SourceGeneration {
		return zero, fmt.Errorf("manifest generation %d is neither rotation source %d nor target %d", manifest.Generation, intent.SourceGeneration, intent.TargetGeneration)
	}
	if intent.Phase == ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		return zero, fmt.Errorf("source manifest conflicts with Committed WAL rotation intent")
	}
	if manifest.ActiveSegmentID != intent.Sealed.ID || manifest.ActiveFileName != intent.Sealed.FileName ||
		manifest.ActiveFirstSequence != intent.Sealed.FirstSequence {
		return zero, fmt.Errorf("source manifest active identity does not match durable rotation intent")
	}
	if len(manifest.Segments) > 0 && manifest.Segments[len(manifest.Segments)-1].LastSequence >= intent.Sealed.FirstSequence {
		return zero, fmt.Errorf("source manifest sealed history conflicts with rotation intent")
	}

	// Fence any writer still targeting the old active path before publishing
	// the new manifest. This also prevents a new writer opening during recovery.
	writerLockPath := filepath.Join(directory, intent.Sealed.FileName) + ".lock"
	writerLock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(writerLockPath)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return zero, fmt.Errorf("old active WAL writer lock exists; recovery refused: %w", err) }
		return zero, fmt.Errorf("acquire durable old active WAL recovery fence: %w", err)
	}
	defer func() { if releaseErr := writerLock.release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release old active WAL recovery fence: %w", releaseErr)); result = zero } }()

	// Re-read and re-verify the sealed bytes only after acquiring the old
	// active writer fence; otherwise a writer could append between the first
	// digest check and the fence acquisition.
	sealedBytes, err = ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(directory, intent.Sealed)
	if err != nil { return zero, fmt.Errorf("re-verify sealed WAL after writer fencing: %w", err) }
	frames, consumed, err = DecodeResourceRecoveryTaskConsumerWALFramesV1(sealedBytes)
	if err != nil || consumed != len(sealedBytes) || len(frames) == 0 {
		if err == nil { err = fmt.Errorf("sealed frame stream is empty or incomplete") }
		return zero, fmt.Errorf("re-validate fenced sealed WAL frames: %w", err)
	}
	if uint64(len(frames)) != intent.Sealed.FrameCount || frames[0].Sequence != intent.Sealed.FirstSequence ||
		frames[len(frames)-1].Sequence != intent.Sealed.LastSequence {
		return zero, fmt.Errorf("fenced sealed WAL frame range does not match durable rotation intent")
	}

	newActivePath := filepath.Join(directory, intent.NextActiveFileName)
	if intent.Phase == ResourceRecoveryTaskConsumerWALRotationPreparedV1 {
		_, statErr := os.Lstat(newActivePath)
		if statErr == nil {
			return zero, fmt.Errorf("replacement active file exists while intent is only Prepared; ownership is ambiguous")
		}
		if !errors.Is(statErr, os.ErrNotExist) { return zero, fmt.Errorf("inspect replacement active WAL file: %w", statErr) }
		if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(directory, intent.NextActiveSegmentID, intent.NextActiveFileName); err != nil {
			return zero, fmt.Errorf("recreate missing replacement active WAL from Prepared intent: %w", err)
		}
		if intent.ActiveCreationToken != "" {
			if err := persistWALActiveCreationOwnerV1(directory, intent.NextActiveFileName, intent.ActiveCreationToken); err != nil {
				return zero, fmt.Errorf("persist recovered replacement active ownership proof: %w", err)
			}
		}
		intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
		intent.UpdatedAt = nextWALRotationIntentUpdatedAtV1(intent.UpdatedAt, time.Now())
		if err := ops.saveIntent(ctx, directory, intent); err != nil {
			return zero, fmt.Errorf("replacement active created but intent phase update failed: %w", err)
		}
	} else if intent.Phase == ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 {
		file, openedInfo, openErr := openVerifiedRegularWALFileV1(newActivePath, "replacement active WAL")
		if openErr != nil { return zero, openErr }
		closeErr := file.Close()
		if closeErr != nil { return zero, fmt.Errorf("close replacement active WAL: %w", closeErr) }
		if openedInfo.Size() != 0 {
			return zero, fmt.Errorf("replacement active WAL contains data; refusing recovery")
		}
		if intent.ActiveCreationToken != "" {
			if err := verifyWALActiveCreationOwnerV1(directory, intent.NextActiveFileName, intent.ActiveCreationToken); err != nil {
				return zero, fmt.Errorf("replacement active ownership proof failed: %w", err)
			}
		}
	} else {
		return zero, fmt.Errorf("intent phase %q cannot be recovered from source manifest", intent.Phase)
	}

	if err := ctx.Err(); err != nil { return zero, err }
	next := manifest
	next.Generation = intent.TargetGeneration
	next.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), manifest.Segments...), intent.Sealed)
	next.ActiveSegmentID = intent.NextActiveSegmentID
	next.ActiveFileName = intent.NextActiveFileName
	next.ActiveFirstSequence = intent.Sealed.LastSequence + 1

	// Validate the exact target state before publishing it. Checking only the
	// source digest is insufficient: a forged or stale target digest would
	// otherwise let recovery commit a Manifest that the durable intent cannot
	// later prove or safely retire.
	if intent.TargetManifestHash != ([32]byte{}) {
		targetDigest, digestErr := WALManifestDigestV1(next)
		if digestErr != nil {
			return zero, fmt.Errorf("digest reconstructed target WAL manifest before recovery publication: %w", digestErr)
		}
		if targetDigest != intent.TargetManifestHash {
			return zero, fmt.Errorf("reconstructed target WAL manifest digest differs from durable rotation intent; refusing publication")
		}
	}
	if err := store.CompareAndSwap(ctx, intent.SourceGeneration, next); err != nil {
		latest, loadErr := store.Load(ctx)
		if loadErr != nil { return zero, errors.Join(fmt.Errorf("publish recovered WAL rotation: %w", err), loadErr) }
		if latest.Generation != intent.TargetGeneration || !walManifestMatchesRotationIntentTargetV1(latest, intent) {
			return zero, fmt.Errorf("publish recovered WAL rotation: %w", err)
		}
		next = latest
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = nextWALRotationIntentUpdatedAtV1(intent.UpdatedAt, time.Now())
	if err := ops.saveIntent(ctx, directory, intent); err != nil {
		return zero, fmt.Errorf("WAL manifest committed during recovery but intent finalization failed: %w", err)
	}
	return next, nil
}

func walManifestMatchesRotationIntentTargetV1(manifest ResourceRecoveryTaskConsumerWALManifestV1, intent ResourceRecoveryTaskConsumerWALRotationIntentV1) bool {
	if manifest.Generation != intent.TargetGeneration ||
		manifest.ActiveSegmentID != intent.NextActiveSegmentID ||
		manifest.ActiveFileName != intent.NextActiveFileName ||
		manifest.ActiveFirstSequence != intent.Sealed.LastSequence+1 ||
		len(manifest.Segments) == 0 ||
		!equalResourceRecoveryTaskConsumerWALSegmentV1(manifest.Segments[len(manifest.Segments)-1], intent.Sealed) {
		return false
	}
	if intent.TargetManifestHash != ([32]byte{}) {
		digest, err := WALManifestDigestV1(manifest)
		return err == nil && digest == intent.TargetManifestHash
	}
	return true
}
