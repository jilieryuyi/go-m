package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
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
	lockPath := filepath.Join(directory, ".wal-rotation.lock")
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return zero, fmt.Errorf("WAL rotation already in progress: %w", err) }
		return zero, fmt.Errorf("acquire WAL rotation lock: %w", err)
	}
	if err := lock.Sync(); err != nil {
		_ = lock.Close(); _ = os.Remove(lockPath)
		return zero, fmt.Errorf("sync WAL rotation lock: %w", err)
	}
	if err := lock.Close(); err != nil { _ = os.Remove(lockPath); return zero, fmt.Errorf("close WAL rotation lock: %w", err) }
	defer os.Remove(lockPath)

	current, err := store.Load(ctx)
	if err != nil { return zero, fmt.Errorf("load WAL manifest before rotation: %w", err) }
	if current.ActiveSegmentID == "" { return zero, fmt.Errorf("WAL manifest has no active segment to rotate") }
	if sealedID != current.ActiveSegmentID {
		return zero, fmt.Errorf("sealed segment ID %q must match current active ID %q", sealedID, current.ActiveSegmentID)
	}
	if sealedFileName == current.ActiveFileName || nextActiveFileName == current.ActiveFileName {
		return zero, fmt.Errorf("rotation output filenames must differ from current active filename")
	}
	if nextActiveID == current.ActiveSegmentID {
		return zero, fmt.Errorf("replacement active segment ID must differ from current active ID")
	}
	if current.Generation == ^uint64(0) { return zero, fmt.Errorf("WAL manifest generation exhausted") }

	activePath := filepath.Join(directory, current.ActiveFileName)
	info, err := os.Lstat(activePath)
	if err != nil { return zero, fmt.Errorf("stat active WAL segment: %w", err) }
	if !info.Mode().IsRegular() { return zero, fmt.Errorf("active WAL segment is not a regular file") }
	data, err := os.ReadFile(activePath)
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

	sealed, err := WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(directory, sealedID, sealedFileName, data)
	if err != nil { return zero, fmt.Errorf("persist sealed WAL segment: %w", err) }
	if err := CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(directory, nextActiveID, nextActiveFileName); err != nil {
		return zero, fmt.Errorf("create replacement active WAL segment: %w", err)
	}
	next := current
	next.Generation++
	next.Segments = append(append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments...), sealed)
	next.ActiveSegmentID = nextActiveID
	next.ActiveFileName = nextActiveFileName
	next.ActiveFirstSequence = last + 1
	if err := store.CompareAndSwap(ctx, current.Generation, next); err != nil {
		return zero, fmt.Errorf("publish WAL rotation manifest (sealed/new files retained for reconciliation): %w", err)
	}

	// The new manifest is authoritative now. The former active file is a
	// duplicate of the sealed copy and can be removed; failure is non-fatal
	// because recovery follows the manifest's sealed filename.
	if err := os.Remove(activePath); err == nil {
		if dir, openErr := os.Open(directory); openErr == nil {
			syncErr := dir.Sync()
			closeErr := dir.Close()
			if syncErr != nil || closeErr != nil {
				return next, errors.Join(syncErr, closeErr)
			}
		} else {
			return next, fmt.Errorf("open WAL directory after active cleanup: %w", openErr)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return next, fmt.Errorf("remove superseded active WAL file after committed rotation: %w", err)
	}
	return next, nil
}
