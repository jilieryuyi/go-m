package runtime

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RotateFileResourceRecoveryTaskConsumerWALV1 seals the manifest's current
// active segment and publishes a new empty active segment. The caller MUST
// stop and join every writer of the active file before calling this function.
// The rotation lock serializes rotators; it cannot stop an independently
// opened WAL writer from appending during the read/seal window.
func RotateFileResourceRecoveryTaskConsumerWALV1(
	ctx context.Context,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	directory, sealedID, sealedFileName, nextActiveID, nextActiveFileName string,
) (result ResourceRecoveryTaskConsumerWALManifestV1, retErr error) {
	var zero ResourceRecoveryTaskConsumerWALManifestV1
	if ctx == nil { return zero, fmt.Errorf("nil WAL rotation context") }
	if err := ctx.Err(); err != nil { return zero, err }
	if store == nil { return zero, fmt.Errorf("nil WAL manifest store") }
	if directory == "" || sealedID == "" || sealedFileName == "" || nextActiveID == "" || nextActiveFileName == "" {
		return zero, fmt.Errorf("WAL rotation directory and segment identities must not be empty")
	}
	for _, name := range []string{sealedFileName, nextActiveFileName} {
		if filepath.Base(name) != name || strings.ContainsAny(name, "/\\\\") || name == "." || name == ".." {
			return zero, fmt.Errorf("invalid WAL rotation filename %q", name)
		}
	}
	if sealedID == nextActiveID || sealedFileName == nextActiveFileName {
		return zero, fmt.Errorf("sealed and next active WAL identities must differ")
	}

	if err := os.MkdirAll(directory, 0700); err != nil { return zero, fmt.Errorf("create WAL rotation directory: %w", err) }
	absoluteDirectory, err := filepath.Abs(directory)
	if err != nil { return zero, fmt.Errorf("resolve WAL rotation directory: %w", err) }
	if filepath.Clean(absoluteDirectory) != filepath.Clean(filepath.Dir(store.path)) {
		return zero, fmt.Errorf("WAL rotation directory must match manifest directory")
	}
	directory = absoluteDirectory
	// Share a filesystem fence with retention so a future GC transaction
	// cannot race rotation's active-to-sealed publication window.
	retentionFence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(directory)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return zero, fmt.Errorf("WAL retention is in progress; rotation refused: %w", err) }
		return zero, fmt.Errorf("acquire WAL retention fence for rotation: %w", err)
	}
	defer func() { if releaseErr := retentionFence.release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release WAL retention fence after rotation: %w", releaseErr)); result = zero } }()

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
	lockPath := filepath.Join(directory, ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return zero, fmt.Errorf("WAL rotation already in progress: %w", err) }
		return zero, fmt.Errorf("acquire durable WAL rotation lock: %w", err)
	}
	defer func() { if releaseErr := lock.release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release WAL rotation lock: %w", releaseErr)); result = zero } }()

	current, err := store.Load(ctx)
	if err != nil { return zero, fmt.Errorf("load WAL manifest before rotation: %w", err) }
	// A prior rotation's ownership tombstone must be replayed before another
	// generation can publish. Otherwise its Manifest digest would become
	// stale and the old sidecar could no longer be safely retired.
	if cleanup, cleanupErr := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, directory); cleanupErr == nil {
		if cleanup.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
			return zero, fmt.Errorf("pending WAL rotation ownership cleanup must be replayed before starting another rotation")
		}
		// If the previous intent unlink failed after its tombstone was
		// persisted, the committed intent still needs retirement. Do that
		// while the matching SidecarRemoved tombstone is available: clearing
		// the intent validates this durable proof and must not be attempted
		// after the tombstone itself has been retired.
		if err := ClearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory, store); err != nil {
			return zero, fmt.Errorf("retire previous committed WAL rotation intent before cleanup tombstone: %w", err)
		}
		if err := retireCompletedWALRotationCleanupUnderLifecycleLocksV1(ctx, directory, store); err != nil {
			return zero, fmt.Errorf("retire completed prior WAL ownership cleanup before rotation: %w", err)
		}
	} else if errors.Is(cleanupErr, os.ErrNotExist) {
		if err := ClearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory, store); err != nil {
			return zero, fmt.Errorf("retire previous committed WAL rotation intent: %w", err)
		}
	} else {
		return zero, fmt.Errorf("inspect pending WAL rotation ownership cleanup before rotation: %w", cleanupErr)
	}
	if current.ActiveSegmentID == "" { return zero, fmt.Errorf("WAL manifest has no active segment to rotate") }
	if sealedID != current.ActiveSegmentID {
		return zero, fmt.Errorf("sealed segment ID %q must match current active ID %q", sealedID, current.ActiveSegmentID)
	}
	if sealedFileName != current.ActiveFileName {
		return zero, fmt.Errorf("sealed filename %q must preserve current active filename %q", sealedFileName, current.ActiveFileName)
	}
	if nextActiveFileName == current.ActiveFileName {
		return zero, fmt.Errorf("replacement active filename must differ from current active filename")
	}
	if nextActiveID == current.ActiveSegmentID {
		return zero, fmt.Errorf("replacement active segment ID must differ from current active ID")
	}
	if current.Generation == ^uint64(0) { return zero, fmt.Errorf("WAL manifest generation exhausted") }

	activePath := filepath.Join(directory, current.ActiveFileName)
	// Claim the exact sibling lock used by FileResourceRecoveryTaskConsumerWALV1.
	// This both rejects an existing writer and prevents a new writer opening
	// between the quiescence check and manifest publication.
	writerLockPath := activePath + ".lock"
	writerLock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(writerLockPath)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return zero, fmt.Errorf("active WAL writer is still present: %w", err) }
		return zero, fmt.Errorf("acquire durable active WAL rotation fence: %w", err)
	}
	defer func() { if releaseErr := writerLock.release(); releaseErr != nil { retErr = errors.Join(retErr, fmt.Errorf("release active WAL rotation fence: %w", releaseErr)); result = zero } }()
	activeFile, _, err := openVerifiedRegularWALFileForUpdateV1(activePath, "active WAL segment")
	if err != nil { return zero, err }
	// Every validation exit must close the descriptor. In particular, corrupt
	// active streams are rejected before publication, but the still-authoritative
	// file must not remain open (Windows prevents TempDir cleanup of open files).
	activeFileClosed := false
	closeActiveFile := func() error {
		if activeFileClosed { return nil }
		activeFileClosed = true
		return activeFile.Close()
	}
	defer func() {
		if closeErr := closeActiveFile(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close active WAL segment after rotation attempt: %w", closeErr))
			result = zero
		}
	}()
	data, err := io.ReadAll(activeFile)
	if err != nil { return zero, fmt.Errorf("read active WAL segment: %w", err) }
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil { return zero, fmt.Errorf("validate active WAL frames: %w", err) }
	if consumed != len(data) || len(frames) == 0 { return zero, fmt.Errorf("active WAL segment must contain a complete non-empty frame stream") }
	if frames[0].Sequence != current.ActiveFirstSequence {
		return zero, fmt.Errorf("active WAL first sequence %d does not match manifest %d", frames[0].Sequence, current.ActiveFirstSequence)
	}
	last := frames[len(frames)-1].Sequence
	if last == ^uint64(0) { return zero, fmt.Errorf("WAL sequence exhausted; cannot create replacement active segment") }
	if err := ctx.Err(); err != nil { return zero, err }

	if err := activeFile.Sync(); err != nil { return zero, fmt.Errorf("sync active WAL segment before sealing: %w", err) }
	if err := closeActiveFile(); err != nil { return zero, fmt.Errorf("close active WAL segment after sealing: %w", err) }
	sealed := ResourceRecoveryTaskConsumerWALSegmentV1{
		ID: sealedID, FileName: sealedFileName, FirstSequence: frames[0].Sequence,
		LastSequence: last, FrameCount: uint64(len(frames)), ByteSize: uint64(len(data)),
		SHA256: sha256.Sum256(data), SealedAt: time.Now().UTC(),
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(ResourceRecoveryTaskConsumerWALManifestV1{
		Version: resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{sealed},
	}); err != nil { return zero, fmt.Errorf("validate sealed WAL metadata: %w", err) }
	next := current
	next.Generation++
	next.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments...), sealed)
	next.ActiveSegmentID = nextActiveID
	next.ActiveFileName = nextActiveFileName
	next.ActiveFirstSequence = last + 1
	sourceManifestHash, err := WALManifestDigestV1(current)
	if err != nil { return zero, fmt.Errorf("digest source WAL manifest before rotation: %w", err) }
	targetManifestHash, err := WALManifestDigestV1(next)
	if err != nil { return zero, fmt.Errorf("digest target WAL manifest before rotation: %w", err) }
	activeCreationToken, err := newWALActiveCreationTokenV1()
	if err != nil { return zero, err }
	intentNow := time.Now().UTC()
	intent := ResourceRecoveryTaskConsumerWALRotationIntentV1{
		Version: resourceRecoveryTaskConsumerWALRotationIntentVersionV1,
		RotationID: fmt.Sprintf("rotation-%020d", current.Generation),
		Phase: ResourceRecoveryTaskConsumerWALRotationPreparedV1,
		SourceGeneration: current.Generation, TargetGeneration: current.Generation + 1,
		Sealed: sealed, SourceManifestHash: sourceManifestHash, TargetManifestHash: targetManifestHash,
		NextActiveSegmentID: nextActiveID, NextActiveFileName: nextActiveFileName,
		ActiveCreationToken: activeCreationToken,
		CreatedAt: intentNow, UpdatedAt: intentNow,
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory, intent); err != nil {
		return zero, fmt.Errorf("persist prepared WAL rotation intent: %w", err)
	}
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(directory, nextActiveID, nextActiveFileName); err != nil {
		return zero, fmt.Errorf("create replacement active WAL segment: %w", err)
	}
	if err := persistWALActiveCreationOwnerV1(directory, nextActiveFileName, activeCreationToken); err != nil {
		return zero, fmt.Errorf("persist replacement active ownership proof (files and Prepared intent retained): %w", err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1
	intent.UpdatedAt = nextWALRotationIntentUpdatedAtV1(intent.UpdatedAt, time.Now())
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory, intent); err != nil {
		return zero, fmt.Errorf("persist active-created WAL rotation intent: %w", err)
	}
	if err := store.CompareAndSwap(ctx, current.Generation, next); err != nil {
		return zero, fmt.Errorf("publish WAL rotation manifest (intent and files retained for reconciliation): %w", err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRotationCommittedV1
	intent.UpdatedAt = nextWALRotationIntentUpdatedAtV1(intent.UpdatedAt, time.Now())
	if err := SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, directory, intent); err != nil {
		return zero, fmt.Errorf("manifest committed but WAL rotation intent finalization failed: %w", err)
	}

	// The former active file is now the sealed file at the same path. The
	// manifest CAS is the publication point; do not rename or delete it.
	return next, nil
}
