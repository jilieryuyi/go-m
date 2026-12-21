package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

 // quarantineAndRemoveVerifiedWALSegmentV1 detaches the current pathname
 // atomically, verifies the moved inode, and only then unlinks it. A replaced
 // inode is left in quarantine for explicit recovery.
func quarantineAndRemoveVerifiedWALSegmentV1(
 path string, expected os.FileInfo, renameFile func(string,string) error, removeFile func(string) error,
) (bool,error) {
 quarantineDir, err := os.MkdirTemp(filepath.Dir(path), ".wal-retention-quarantine-")
 if err != nil { return false, fmt.Errorf("create quarantine directory: %w",err) }
 quarantinePath := filepath.Join(quarantineDir, filepath.Base(path))
 if err := renameFile(path,quarantinePath); err != nil {
  _ = os.Remove(quarantineDir)
  if errors.Is(err,os.ErrNotExist) { return false,nil }
  return false,fmt.Errorf("quarantine segment: %w",err)
 }
 quarantined,err := os.Lstat(quarantinePath)
 if err != nil { return false,fmt.Errorf("stat quarantined segment (preserved at %q): %w",quarantinePath,err) }
 if !quarantined.Mode().IsRegular() || !os.SameFile(expected,quarantined) {
  return false,fmt.Errorf("segment changed identity during quarantine; unexpected inode preserved at %q",quarantinePath)
 }
 if err := removeFile(quarantinePath); err != nil && !errors.Is(err,os.ErrNotExist) {
  // Restore the verified inode to its original name when that name is still
  // vacant, preserving retry semantics after a transient unlink failure.
  if _, statErr := os.Lstat(path); errors.Is(statErr,os.ErrNotExist) {
   if restoreErr := renameFile(quarantinePath,path); restoreErr == nil {
    _ = os.Remove(quarantineDir)
    return false,fmt.Errorf("remove verified segment: %w",err)
   } else {
    return false,errors.Join(fmt.Errorf("remove verified segment (preserved at %q): %w",quarantinePath,err),fmt.Errorf("restore retained segment path: %w",restoreErr))
   }
  }
  return false,fmt.Errorf("remove verified segment (preserved at %q): %w",quarantinePath,err)
 }
 if err := os.Remove(quarantineDir); err != nil && !errors.Is(err,os.ErrNotExist) {
  return false,fmt.Errorf("remove empty quarantine directory %q: %w",quarantineDir,err)
 }
 return true,nil
}

func FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) error {
	return finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsV1(
		ctx, directory, store, os.Rename, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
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
) (retErr error) {
	if renameFile == nil || removeFile == nil || syncDirectory == nil {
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
	fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(absolute)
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

	readerGate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(absolute)
	if err != nil {
		return fmt.Errorf("acquire WAL finalization reader gate: %w", err)
	}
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
			continue // idempotent retry after a prior unlink.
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
		current, err := os.Lstat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) { continue }
			return fmt.Errorf("recheck retained WAL segment %q: %w", segment.ID, err)
		}
		if !os.SameFile(info, current) || !current.Mode().IsRegular() {
			return fmt.Errorf("retained WAL segment %q changed identity before quarantine", segment.ID)
		}
		removed, quarantineErr := quarantineAndRemoveVerifiedWALSegmentV1(path, info, renameFile, removeFile)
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
