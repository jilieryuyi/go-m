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

// FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1 completes the
// post-publication half of a retention transaction. It acquires the same
// durable retention fence used by rotation, verifies that the authoritative
// Manifest no longer references any selected segment, removes only regular
// files whose exact size and SHA-256 still match the immutable intent, syncs
// the directory, and advances the durable intent through FilesRemoved to
// Committed.
//
// It is safe to retry after a crash: a missing selected file is treated as
// already removed, but only after the Manifest/intent relationship is checked.
// This function never removes a file still referenced by the Manifest.

	// removeWALRetentionQuarantineDirectoryIfUnchangedV1 only retires the
// directory created by this attempt. A replaced path (for example, a symlink)
// is preserved rather than passed to the remover.
func removeWALRetentionQuarantineDirectoryIfUnchangedV1(
	path string,
	expected os.FileInfo,
	removeFile func(string) error,
) error {
	current, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect quarantine directory before cleanup: %w", err)
	}
	if expected == nil || !current.IsDir() || !os.SameFile(expected, current) {
		return fmt.Errorf("WAL quarantine directory changed identity; preserving replacement at %q", path)
	}
	if err := removeFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// quarantineAndRemoveVerifiedWALSegmentV1 detaches the current pathname
	// atomically, verifies the moved inode, and only then unlinks it. A replaced
	// inode is left in quarantine for explicit recovery.
func quarantineAndRemoveVerifiedWALSegmentV1(
	path string, segment ResourceRecoveryTaskConsumerWALSegmentV1, expected os.FileInfo,
	renameFile func(string,string) error, removeFile func(string) error,
	syncDirectory func(string) error,
	removeDirectory ...func(string, os.FileInfo, func(string) error) error,
) (bool,error) {
	return quarantineAndRemoveVerifiedWALSegmentInDirectoryV1(path, segment, expected, filepath.Dir(path), renameFile, removeFile, syncDirectory, removeDirectory...)
}

// quarantineAndRemoveVerifiedWALSegmentInDirectoryV1 stages the segment in a
// directory whose pathname remains independent of the source directory being
// identity-checked. Recovery passes the WAL root here so a replacement of the
// source quarantine directory cannot redirect verification or unlink.
func quarantineAndRemoveVerifiedWALSegmentInDirectoryV1(
	path string, segment ResourceRecoveryTaskConsumerWALSegmentV1, expected os.FileInfo,
	quarantineParent string,
	renameFile func(string,string) error, removeFile func(string) error,
	syncDirectory func(string) error,
	removeDirectory ...func(string, os.FileInfo, func(string) error) error,
) (bool,error) {
	retireDirectory := func(path string, expected os.FileInfo) error {
		if len(removeDirectory) > 0 && removeDirectory[0] != nil {
			return removeDirectory[0](path, expected, syncDirectory)
		}
		return removeWALRetentionQuarantineDirectoryIfUnchangedV1(path, expected, removeFile)
	}
	if syncDirectory == nil { return false, fmt.Errorf("WAL retention directory sync operation is required") }
	if quarantineParent == "" { return false, fmt.Errorf("WAL quarantine parent directory is required") }
	sourceDirectory := filepath.Dir(path)
	syncQuarantineParent := func() error {
		if filepath.Clean(quarantineParent) == filepath.Clean(sourceDirectory) {
			return nil
		}
		return syncDirectory(quarantineParent)
	}
	quarantineDir, err := os.MkdirTemp(quarantineParent, ".wal-retention-quarantine-")
	if err != nil { return false, fmt.Errorf("create quarantine directory: %w",err) }
	quarantineDirInfo, err := os.Lstat(quarantineDir)
	if err != nil { return false, fmt.Errorf("inspect newly created quarantine directory %q: %w", quarantineDir, err) }
	if !quarantineDirInfo.IsDir() { return false, fmt.Errorf("new quarantine path %q is not a directory", quarantineDir) }
	quarantinePath := filepath.Join(quarantineDir, filepath.Base(path))
	if err := renameFile(path, quarantinePath); err != nil {
		cleanupErr := retireDirectory(quarantineDir, quarantineDirInfo)
		if errors.Is(cleanupErr, os.ErrNotExist) { cleanupErr = nil }
		// Creating and then retiring the temporary quarantine directory still
		// changes the WAL root namespace. Persist that cleanup before treating
		// a missing source as an idempotent no-op or returning the rename error.
		syncErr := syncDirectory(sourceDirectory)
		parentSyncErr := syncQuarantineParent()
		var resultErr error
		resultErr = errors.Join(resultErr, fmt.Errorf("quarantine segment: %w", err))
		if cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove unused quarantine directory %q: %w", quarantineDir, cleanupErr))
		}
		sourceMissing := false
		if errors.Is(err, os.ErrNotExist) {
			_, sourceStatErr := os.Lstat(path)
			if errors.Is(sourceStatErr, os.ErrNotExist) {
				sourceMissing = true
			} else if sourceStatErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("inspect original WAL segment after failed quarantine: %w", sourceStatErr))
			}
		}
		if syncErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("sync source WAL directory after failed quarantine: %w", syncErr))
		}
		if parentSyncErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("sync quarantine parent after failed quarantine: %w", parentSyncErr))
		}
		if sourceMissing && cleanupErr == nil && syncErr == nil && parentSyncErr == nil { return false, nil }
		return false, resultErr
	}
	quarantined,err := os.Lstat(quarantinePath)
	if err != nil { return false,fmt.Errorf("stat quarantined segment (preserved at %q): %w",quarantinePath,err) }
	if !quarantined.Mode().IsRegular() || !os.SameFile(expected,quarantined) {
		return false,fmt.Errorf("segment changed identity during quarantine; unexpected inode preserved at %q",quarantinePath)
	}
	// Make the move durable before unlinking. Both directories participate in
	// the cross-directory rename and must be synchronized independently.
	if err := syncDirectory(quarantineDir); err != nil {
		return false,fmt.Errorf("sync quarantine directory after segment move: %w",err)
	}
	if err := syncDirectory(sourceDirectory); err != nil {
		return false,fmt.Errorf("sync source WAL directory after segment move: %w",err)
	}
	if err := syncQuarantineParent(); err != nil {
		return false,fmt.Errorf("sync quarantine parent after segment move: %w",err)
	}
	// Re-hash the moved inode itself. The earlier path-based read can race with
	// an in-place writer even when the inode remains unchanged.
	file, err := os.Open(quarantinePath)
	if err != nil { return false,fmt.Errorf("open quarantined segment for final verification: %w",err) }
	opened, statErr := file.Stat()
	if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(quarantined,opened) {
		closeErr := file.Close()
		if statErr != nil { return false,errors.Join(fmt.Errorf("stat quarantined segment for final verification: %w",statErr),closeErr) }
		return false,errors.Join(fmt.Errorf("quarantined segment identity changed before final verification"),closeErr)
	}
	readLimit := int64(^uint64(0) >> 1)
	if segment.ByteSize < uint64(readLimit) { readLimit = int64(segment.ByteSize)+1 }
	data, readErr := io.ReadAll(io.LimitReader(file,readLimit))
	closeErr := file.Close()
	if readErr != nil { return false,errors.Join(fmt.Errorf("read quarantined segment for final verification: %w",readErr),closeErr) }
	if closeErr != nil { return false,fmt.Errorf("close quarantined segment after final verification: %w",closeErr) }
	after, statErr := os.Lstat(quarantinePath)
	if statErr != nil || !after.Mode().IsRegular() || !os.SameFile(opened,after) {
		if statErr != nil { return false,fmt.Errorf("recheck quarantined segment after final verification: %w",statErr) }
		return false,fmt.Errorf("quarantined segment identity changed during final verification")
	}
	if uint64(len(data)) != segment.ByteSize || sha256.Sum256(data) != segment.SHA256 {
		return false,fmt.Errorf("quarantined segment does not match immutable size and SHA-256; preserved at %q",quarantinePath)
	}
	if err := removeFile(quarantinePath); err != nil && !errors.Is(err,os.ErrNotExist) {
		// Restore the verified inode to its original name when that name is still
		// vacant, preserving retry semantics after a transient unlink failure.
		if _, statErr := os.Lstat(path); errors.Is(statErr,os.ErrNotExist) {
			if restoreErr := renameFile(quarantinePath, path); restoreErr == nil {
				quarantineSyncErr := syncDirectory(quarantineDir)
				sourceSyncErr := syncDirectory(sourceDirectory)
				parentSyncErr := syncQuarantineParent()
				if quarantineSyncErr != nil || sourceSyncErr != nil || parentSyncErr != nil {
					return false, errors.Join(
						fmt.Errorf("remove verified segment: %w", err),
						quarantineSyncErr,
						sourceSyncErr,
						parentSyncErr,
					)
				}
				if removeDirErr := retireDirectory(quarantineDir, quarantineDirInfo); removeDirErr != nil && !errors.Is(removeDirErr, os.ErrNotExist) {
					return false, errors.Join(
						fmt.Errorf("remove verified segment: %w", err),
						fmt.Errorf("remove empty quarantine directory %q: %w", quarantineDir, removeDirErr),
					)
				}
				if syncErr := syncQuarantineParent(); syncErr != nil {
					return false, errors.Join(
						fmt.Errorf("remove verified segment: %w", err),
						fmt.Errorf("sync quarantine parent after cleanup: %w", syncErr),
					)
				}
				return false, fmt.Errorf("remove verified segment: %w", err)
			} else {
				return false,errors.Join(fmt.Errorf("remove verified segment (preserved at %q): %w",quarantinePath,err),fmt.Errorf("restore retained segment path: %w",restoreErr))
			}
		}
		return false,fmt.Errorf("remove verified segment (preserved at %q): %w",quarantinePath,err)
	}
	// The unlink changes the quarantine directory, not the WAL root. Persist
	// that namespace update before removing the quarantine directory itself.
	if err := syncDirectory(quarantineDir); err != nil {
		return false,fmt.Errorf("sync quarantine directory after segment unlink: %w",err)
	}
	if err := retireDirectory(quarantineDir, quarantineDirInfo); err != nil && !errors.Is(err,os.ErrNotExist) {
		return false,fmt.Errorf("remove empty quarantine directory %q: %w",quarantineDir,err)
	}
	if err := syncQuarantineParent(); err != nil {
		return false,fmt.Errorf("sync quarantine parent after quarantine removal: %w",err)
	}
	return true,nil
}

// recoverQuarantinedWALRetentionSegmentV1 completes a prior finalizer
// attempt that crashed after atomically moving a selected segment out of the
// WAL root. A missing original pathname is not sufficient evidence of deletion:
// the matching quarantine entry must also be checked against the immutable
// size and SHA-256 before it can be unlinked.
func isWALRetentionQuarantineDirectoryV1(directory string, entry os.DirEntry) (bool, error) {
	if entry == nil || !strings.HasPrefix(entry.Name(), ".wal-retention-quarantine-") {
		return false, nil
	}
	info, err := os.Lstat(filepath.Join(directory, entry.Name()))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect WAL quarantine directory %q: %w", entry.Name(), err)
	}
	// DirEntry.IsDir relies on the directory-entry type supplied by the
	// filesystem. Some filesystems report DT_UNKNOWN; Lstat obtains the
	// actual type while ensuring symlinked directories are never followed.
	return info.Mode().IsDir(), nil
}

func recoverQuarantinedWALRetentionSegmentV1(
	directory string,
	segment ResourceRecoveryTaskConsumerWALSegmentV1,
	renameFile func(string, string) error,
	removeFile func(string) error,
	syncDirectory func(string) error,
	removeDirectory ...func(string, os.FileInfo, func(string) error) error,
) (bool, error) {
	return recoverQuarantinedWALRetentionSegmentWithExpectedInfoV1(directory, segment, nil, renameFile, removeFile, syncDirectory, removeDirectory...)
}

// expectedInfo is supplied when the source disappeared after this finalizer
// already verified its contents; recovery must then find that exact inode.
func recoverQuarantinedWALRetentionSegmentWithExpectedInfoV1(
	directory string,
	segment ResourceRecoveryTaskConsumerWALSegmentV1,
	expectedInfo os.FileInfo,
	renameFile func(string, string) error,
	removeFile func(string) error,
	syncDirectory func(string) error,
	removeDirectory ...func(string, os.FileInfo, func(string) error) error,
) (bool, error) {
	retireDirectory := func(path string, expected os.FileInfo) error {
		if len(removeDirectory) > 0 && removeDirectory[0] != nil {
			return removeDirectory[0](path, expected, syncDirectory)
		}
		return removeWALRetentionQuarantineDirectoryIfUnchangedV1(path, expected, removeFile)
	}
	if syncDirectory == nil { return false, fmt.Errorf("WAL retention directory sync operation is required") }
	entries, err := os.ReadDir(directory)
	if err != nil { return false, fmt.Errorf("read WAL directory for quarantined segment recovery: %w", err) }
	// A selected filename must have at most one quarantine candidate.
	// Preflight every directory before deleting anything; ambiguous recovery
	// preserves all candidates for explicit repair.
	candidates := 0
	for _, entry := range entries {
		isDirectory, directoryErr := isWALRetentionQuarantineDirectoryV1(directory, entry)
		if directoryErr != nil { return false, directoryErr }
		if !isDirectory { continue }
		candidate := filepath.Join(directory, entry.Name(), segment.FileName)
		_, statErr := os.Lstat(candidate)
		if statErr == nil {
			candidates++
			if candidates > 1 {
				return false, fmt.Errorf("multiple quarantined WAL candidates found for segment %q; refusing ambiguous recovery", segment.ID)
			}
			continue
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return false, fmt.Errorf("inspect quarantined WAL candidate %q: %w", segment.ID, statErr)
		}
	}
	found := false
	for _, entry := range entries {
		isDirectory, directoryErr := isWALRetentionQuarantineDirectoryV1(directory, entry)
		if directoryErr != nil { return found, directoryErr }
		if !isDirectory { continue }
		quarantineDir := filepath.Join(directory, entry.Name())
		quarantineDirInfo, dirStatErr := os.Lstat(quarantineDir)
		if dirStatErr != nil {
			if errors.Is(dirStatErr, os.ErrNotExist) {
				continue
			}
			return found, fmt.Errorf("inspect WAL quarantine directory %q before recovery: %w", entry.Name(), dirStatErr)
		}
		if !quarantineDirInfo.IsDir() {
			return found, fmt.Errorf("WAL quarantine path %q changed type before recovery", entry.Name())
		}
		path := filepath.Join(quarantineDir, segment.FileName)
		info, statErr := os.Lstat(path)
		if errors.Is(statErr, os.ErrNotExist) {
			// A quarantine directory may belong to another selected segment.
			// Remove it only when it is actually empty; never disturb another
			// in-flight recovery entry.
			quarantinedEntries, readErr := os.ReadDir(quarantineDir)
			if readErr != nil { return found, fmt.Errorf("read WAL quarantine %q: %w", quarantineDir, readErr) }
			if len(quarantinedEntries) == 0 {
				// A previous process may have unlinked the file but crashed
				// before syncing this directory. Sync it before retiring it.
				if err := syncDirectory(quarantineDir); err != nil {
					return found, fmt.Errorf("sync empty WAL quarantine before retirement: %w", err)
				}
				if err := retireDirectory(quarantineDir, quarantineDirInfo); err != nil && !errors.Is(err, os.ErrNotExist) {
					return found, fmt.Errorf("retire empty WAL quarantine %q: %w", quarantineDir, err)
				}
				if err := syncDirectory(directory); err != nil {
					return found, fmt.Errorf("sync directory after retiring empty WAL quarantine: %w", err)
				}
			}
			continue
		}
		if statErr != nil { return found, fmt.Errorf("inspect quarantined WAL segment %q: %w", segment.ID, statErr) }
		if !info.Mode().IsRegular() { return found, fmt.Errorf("quarantined WAL segment %q is not a regular file", segment.ID) }
		if expectedInfo != nil && !os.SameFile(expectedInfo, info) {
			return found, fmt.Errorf("quarantined WAL segment %q does not match the previously verified source identity", segment.ID)
		}
		file, err := os.Open(path)
		if err != nil { return found, fmt.Errorf("open quarantined WAL segment %q: %w", segment.ID, err) }
		opened, statErr := file.Stat()
		if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
			closeErr := file.Close()
			if statErr != nil { return found, errors.Join(fmt.Errorf("stat quarantined WAL segment %q: %w", segment.ID, statErr), closeErr) }
			return found, errors.Join(fmt.Errorf("quarantined WAL segment %q changed identity before verification", segment.ID), closeErr)
		}
		readLimit := int64(^uint64(0) >> 1)
		if segment.ByteSize < uint64(readLimit) { readLimit = int64(segment.ByteSize) + 1 }
		data, readErr := io.ReadAll(io.LimitReader(file, readLimit))
		closeErr := file.Close()
		if readErr != nil { return found, errors.Join(fmt.Errorf("read quarantined WAL segment %q: %w", segment.ID, readErr), closeErr) }
		if closeErr != nil { return found, fmt.Errorf("close quarantined WAL segment %q: %w", segment.ID, closeErr) }
		after, statErr := os.Lstat(path)
		if statErr != nil || !after.Mode().IsRegular() || !os.SameFile(opened, after) {
			if statErr != nil { return found, fmt.Errorf("recheck quarantined WAL segment %q: %w", segment.ID, statErr) }
			return found, fmt.Errorf("quarantined WAL segment %q changed identity during verification", segment.ID)
		}
		if uint64(len(data)) != segment.ByteSize || sha256.Sum256(data) != segment.SHA256 {
			return found, fmt.Errorf("quarantined WAL segment %q does not match immutable size and SHA-256", segment.ID)
		}
		// Stage recovery outside the candidate directory. The candidate's parent
		// may be replaced after its rename is synced; keeping the temporary inode
		// under the WAL root lets verification and unlink continue without
		// traversing the substituted path.
		removed, err := quarantineAndRemoveVerifiedWALSegmentInDirectoryV1(
			path, segment, info, directory, renameFile, removeFile, syncDirectory, removeDirectory...,
		)
		if err != nil { return found, fmt.Errorf("finish quarantined WAL segment %q: %w", segment.ID, err) }
		if removed {
			found = true
			// A quarantine directory can contain more than one selected
			// segment after a crash or a grouped recovery attempt. Retire it
			// only after the current entry is gone and the directory is empty;
			// otherwise preserve the remaining candidates for their own pass.
			remaining, readErr := os.ReadDir(quarantineDir)
			if errors.Is(readErr, os.ErrNotExist) {
				// quarantineAndRemoveVerifiedWALSegmentV1 may already have
				// retired this now-empty directory. The fallback retirement
				// path does not own the parent sync, so keep this barrier even
				// when the directory disappeared before this second check.
				if err := syncDirectory(directory); err != nil {
					return found, fmt.Errorf("sync directory after recovering quarantined WAL segment: %w", err)
				}
				continue
			}
			if readErr != nil {
				return found, fmt.Errorf("inspect recovered WAL quarantine %q before cleanup: %w", quarantineDir, readErr)
			}
			if len(remaining) == 0 {
				if err := retireDirectory(quarantineDir, quarantineDirInfo); err != nil && !errors.Is(err, os.ErrNotExist) {
					return found, fmt.Errorf("remove recovered empty WAL quarantine %q: %w", quarantineDir, err)
				}
			}
			if err := syncDirectory(directory); err != nil {
				return found, fmt.Errorf("sync directory after recovering quarantined WAL segment: %w", err)
			}
		}
	}
	return found, nil
}

func FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) error {
	return finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsV1(
		ctx, directory, store, os.Rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
		removeWALRetentionQuarantineDirectoryAtV1,
	)
}

// The operation seam keeps unlink and directory durability failures
// deterministic in tests without changing the public finalization contract.
func finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	renameFile func(string, string) error,
	removeFile func(string) error,
	syncDirectory func(string) error,
	removeDirectory ...func(string, os.FileInfo, func(string) error) error,
) error {
	return finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
		ctx, directory, store, renameFile, removeFile, syncDirectory, removeDirectory, os.Lstat,
	)
}

// The final source-path identity recheck is injectable so the disappearance
// race can be exercised deterministically without timing-dependent goroutines.
func finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	renameFile func(string, string) error,
	removeFile func(string) error,
	syncDirectory func(string) error,
	removeDirectory []func(string, os.FileInfo, func(string) error) error,
	lstatPath func(string) (os.FileInfo, error),
	lockOpsOverride ...fileResourceRecoveryTaskConsumerWALLockOpsV1,
) (retErr error) {
	if renameFile == nil || removeFile == nil || syncDirectory == nil || lstatPath == nil {
		return fmt.Errorf("WAL retention finalization operations are required")
	}
	if ctx == nil {
		return fmt.Errorf("nil WAL retention finalization context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if directory == "" || store == nil {
		return fmt.Errorf("WAL retention directory and Manifest store are required")
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return fmt.Errorf("resolve WAL retention directory: %w", err)
	}
	if filepath.Clean(filepath.Dir(store.path)) != filepath.Clean(absolute) {
		return fmt.Errorf("WAL retention directory must match Manifest directory")
	}
	lockOps := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	if len(lockOpsOverride) > 0 {
		lockOps = lockOpsOverride[0]
	}
	fencePath := filepath.Join(absolute, resourceRecoveryTaskConsumerWALRetentionFenceNameV1)
	fence, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(fencePath, lockOps)
	if err != nil {
		return fmt.Errorf("acquire WAL retention finalization fence: %w", err)
	}
	fenceHeld := true
	releaseFence := func() error {
		if !fenceHeld {
			return nil
		}
		fenceHeld = false
		return fence.release()
	}
	defer func() {
		if releaseErr := releaseFence(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL retention finalization fence: %w", releaseErr))
		}
	}()

	readerGateLock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(
		filepath.Join(absolute, resourceRecoveryTaskConsumerWALReaderGateV1), lockOps,
	)
	if err != nil {
		return fmt.Errorf("acquire WAL finalization reader gate: %w", err)
	}
	readerGate := &FileResourceRecoveryTaskConsumerWALReaderGateV1{directory: absolute, lock: readerGateLock}
	readerGateHeld := true
	releaseReaderGate := func() error {
		if !readerGateHeld {
			return nil
		}
		readerGateHeld = false
		return readerGate.Release()
	}
	defer func() {
		if releaseErr := releaseReaderGate(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL finalization reader gate: %w", releaseErr))
		}
	}()

	readerCount, err := readerGate.ReaderCount()
	if err != nil {
		return err
	}
	if readerCount > 0 {
		return fmt.Errorf("%w: %d", ErrResourceRecoveryTaskConsumerWALActiveReadersV1, readerCount)
	}

	intent, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, absolute)
	if err != nil {
		return fmt.Errorf("load WAL retention intent: %w", err)
	}
	if intent.Phase == ResourceRecoveryTaskConsumerWALRetentionCommittedV1 {
		// A committed intent with an embedded anchor is also the recovery
		// evidence for the trust-boundary record. Never acknowledge it when
		// the on-disk anchor is missing, corrupt, or behind this transaction.
		if intent.Anchor.Version != 0 {
			current, anchorErr := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, absolute)
			if anchorErr != nil {
				return fmt.Errorf("verify committed WAL retention anchor: %w", anchorErr)
			}
			if current.StreamID != intent.Anchor.StreamID ||
				current.WALInstanceID != intent.Anchor.WALInstanceID || current.WALPath != intent.Anchor.WALPath ||
				current.ManifestGeneration < intent.Anchor.ManifestGeneration ||
				current.ThroughSequence < intent.Anchor.ThroughSequence ||
				current.CheckpointRevision < intent.Anchor.CheckpointRevision ||
				current.SnapshotRevision < intent.Anchor.SnapshotRevision {
				return fmt.Errorf("on-disk WAL retention anchor does not cover committed intent")
			}
			if current.ManifestGeneration == intent.Anchor.ManifestGeneration && current != intent.Anchor {
				return fmt.Errorf("on-disk WAL retention anchor differs from committed intent")
			}
			if current.ManifestGeneration > intent.Anchor.ManifestGeneration {
				if !current.CreatedAt.After(intent.Anchor.CreatedAt) || current.ThroughSequence <= intent.Anchor.ThroughSequence {
					return fmt.Errorf("on-disk WAL retention anchor is not a later epoch than committed intent")
				}
				// Every later anchor must retain evidence that it extends an
				// existing chain. When it is the immediate next Manifest
				// generation, its predecessor is knowable and must be this
				// committed transaction's exact anchor.
				if current.PreviousAnchorHash == ([32]byte{}) {
					return fmt.Errorf("later WAL retention anchor is missing its predecessor link")
				}
				if intent.Anchor.ManifestGeneration == ^uint64(0) ||
					current.ManifestGeneration != intent.Anchor.ManifestGeneration+1 {
					return fmt.Errorf("later WAL retention anchor skips the committed intent generation; predecessor chain cannot be verified")
				}
				if current.PreviousAnchorHash != intent.Anchor.AnchorHash {
					return fmt.Errorf("later WAL retention anchor does not extend committed intent anchor")
				}
			}
		}
		// The prior attempt may have atomically replaced the intent with the
		// Committed phase but failed to sync the parent directory. A visible
		// Committed record is not a durable commit acknowledgement until this
		// retry successfully synchronizes the directory entry.
		if err := syncDirectory(absolute); err != nil {
			return fmt.Errorf("sync WAL directory to confirm committed retention intent: %w", err)
		}
		return nil
	}
	if intent.Phase != ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 &&
		intent.Phase != ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1 {
		return fmt.Errorf("WAL retention finalization requires ManifestPublished or FilesRemoved intent, got %q", intent.Phase)
	}
	manifest, err := store.Load(ctx)
	if err != nil {
		return fmt.Errorf("load WAL Manifest before retained-file removal: %w", err)
	}
	if manifest.Generation != intent.TargetManifestGeneration {
		return fmt.Errorf("WAL Manifest generation %d does not match retention target %d", manifest.Generation, intent.TargetManifestGeneration)
	}
	// Generation alone is not publication evidence: a different Manifest may
	// have been rewritten at the same generation after the intent was stored.
	// New intents carry the exact target digest; preserve compatibility with
	// older intents that predate digest binding, but enforce it whenever present.
	if intent.TargetManifestHash != ([32]byte{}) {
		targetHash, err := WALManifestDigestV1(manifest)
		if err != nil {
			return fmt.Errorf("digest target WAL Manifest before retained-file removal: %w", err)
		}
		if targetHash != intent.TargetManifestHash {
			return fmt.Errorf("target WAL Manifest digest does not match retention intent; refusing file removal")
		}
	}
	referenced := make(map[string]struct{}, len(manifest.Segments))
	for _, segment := range manifest.Segments {
		referenced[segment.ID] = struct{}{}
		referenced[segment.FileName] = struct{}{}
	}
	for _, segment := range intent.Segments {
		if _, ok := referenced[segment.ID]; ok {
			return fmt.Errorf("retained WAL segment %q is still referenced by Manifest", segment.ID)
		}
		if _, ok := referenced[segment.FileName]; ok {
			return fmt.Errorf("retained WAL file %q is still referenced by Manifest", segment.FileName)
		}
	}
	// Publish the immutable checkpoint anchor only after the exact target
	// Manifest is authoritative, but before the first unlink. The complete
	// anchor is embedded in the durable intent, so a crash here is retryable.
	if intent.Anchor.Version != 0 {
		if err := SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, absolute, intent.Anchor); err != nil {
			return fmt.Errorf("persist WAL retention anchor before file removal: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	removedAny := false
	for _, segment := range intent.Segments {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(absolute, segment.FileName)
		info, statErr := os.Lstat(path)
		if errors.Is(statErr, os.ErrNotExist) {
			// The previous process may have crashed after moving this file
			// into quarantine but before unlinking it. Recover that exact
			// selected file before treating the original name as removed.
			if _, recoveryErr := recoverQuarantinedWALRetentionSegmentV1(absolute, segment, renameFile, removeFile, syncDirectory, removeDirectory...); recoveryErr != nil {
				return fmt.Errorf("recover quarantined retained WAL segment %q: %w", segment.ID, recoveryErr)
			}
			continue // absent at both original and verified quarantine paths.
		}
		if statErr != nil {
			return fmt.Errorf("stat retained WAL segment %q: %w", segment.ID, statErr)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refuse to remove non-regular retained WAL segment %q", segment.ID)
		}
		if _, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(absolute, segment); err != nil {
			return fmt.Errorf("refuse to remove unverified retained WAL segment %q: %w", segment.ID, err)
		}
		// Atomically detach the directory entry into a private quarantine
		// directory, then verify the moved inode before unlinking it. A plain
		// Lstat followed by Remove(path) has a TOCTOU window in which a
		// replacement file could be deleted.
		current, err := lstatPath(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				// The pathname can disappear after the verified read but before
				// quarantine. Do not treat that race as proof of deletion: the
				// inode may have been moved into quarantine in the meantime.
				recovered, recoveryErr := recoverQuarantinedWALRetentionSegmentWithExpectedInfoV1(absolute, segment, info, renameFile, removeFile, syncDirectory, removeDirectory...)
				if recoveryErr != nil {
					return fmt.Errorf("recover retained WAL segment %q after pathname disappeared: %w", segment.ID, recoveryErr)
				}
				if !recovered {
					// This iteration already observed and verified the source file.
					// Its subsequent disappearance must be accounted for by the
					// exact quarantined inode, not silently accepted as deletion.
					return fmt.Errorf("retained WAL segment %q disappeared before final identity recheck without a recoverable quarantine candidate", segment.ID)
				}
				continue
			}
			return fmt.Errorf("recheck retained WAL segment %q: %w", segment.ID, err)
		}
		if !os.SameFile(info, current) || !current.Mode().IsRegular() {
			return fmt.Errorf("retained WAL segment %q changed identity before quarantine", segment.ID)
		}
		removed, quarantineErr := quarantineAndRemoveVerifiedWALSegmentV1(path, segment, info, renameFile, removeFile, syncDirectory, removeDirectory...)
		if quarantineErr != nil { return fmt.Errorf("finalize retained WAL segment %q: %w", segment.ID, quarantineErr) }
		if !removed { continue }
		removedAny = true
	}
	// Sync even when every file was already absent: this closes the crash
	// window where an earlier unlink succeeded but its directory sync failed.
	if err := syncDirectory(absolute); err != nil {
		return fmt.Errorf("sync WAL directory after retained-file removal: %w", err)
	}
	_ = removedAny // retained for diagnostics/debugger inspection without changing semantics.

	if intent.Phase == ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 {
		intent.Phase = ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1
		intent.UpdatedAt = time.Now().UTC()
		if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, absolute, intent); err != nil {
			return fmt.Errorf("WAL files removed but FilesRemoved intent persistence failed: %w", err)
		}
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRetentionCommittedV1
	intent.UpdatedAt = time.Now().UTC()
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, absolute, intent); err != nil {
		return fmt.Errorf("WAL retention files removed but Committed intent persistence failed: %w", err)
	}
	return nil
}
