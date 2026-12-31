package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	walRotationCleanupRecordVersionV1 = 1
	maxWALRotationCleanupRecordBytesV1 = 1 << 20
)

type ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1 string

const (
	ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1 = "prepared"
	ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1 = "sidecar_removed"
)

// ResourceRecoveryTaskConsumerWALRotationCleanupV1 is a durable tombstone
// authorizing retirement of exactly one rotation ownership sidecar. It is
// separate from the rotation intent because cleanup must remain restartable
// after the committed intent itself has been retired.
type ResourceRecoveryTaskConsumerWALRotationCleanupV1 struct {
	Version int `json:"version"`
	RotationID string `json:"rotation_id"`
	Phase ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1 `json:"phase"`
	TargetGeneration uint64 `json:"target_generation"`
	ActiveFileName string `json:"active_file_name"`
	ActiveCreationToken string `json:"active_creation_token"`
	TargetManifestHash [32]byte `json:"target_manifest_hash"`
}

var ErrResourceRecoveryTaskConsumerWALRotationCleanupDurabilityUncertainV1 = errors.New("WAL rotation cleanup record durability is uncertain")

func ValidateResourceRecoveryTaskConsumerWALRotationCleanupV1(record ResourceRecoveryTaskConsumerWALRotationCleanupV1) error {
	if record.Version != walRotationCleanupRecordVersionV1 { return fmt.Errorf("unsupported WAL rotation cleanup record version %d", record.Version) }
	if record.RotationID == "" || strings.ContainsAny(record.RotationID, "/\\\\") || record.RotationID == "." || record.RotationID == ".." { return fmt.Errorf("invalid WAL rotation cleanup rotation ID") }
	if record.TargetGeneration == 0 { return fmt.Errorf("WAL rotation cleanup target generation must be nonzero") }
	if record.ActiveFileName == "" || filepath.Base(record.ActiveFileName) != record.ActiveFileName || strings.ContainsAny(record.ActiveFileName, "/\\\\") || record.ActiveFileName == "." || record.ActiveFileName == ".." { return fmt.Errorf("invalid WAL rotation cleanup active filename") }
	if len(record.ActiveCreationToken) != 64 { return fmt.Errorf("invalid WAL rotation cleanup ownership token length") }
	for _, c := range record.ActiveCreationToken { if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') { return fmt.Errorf("invalid WAL rotation cleanup ownership token") } }
	if record.TargetManifestHash == ([32]byte{}) { return fmt.Errorf("WAL rotation cleanup requires a target manifest digest") }
	switch record.Phase {
	case ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1, ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1:
	default: return fmt.Errorf("invalid WAL rotation cleanup phase %q", record.Phase)
	}
	return nil
}

func walRotationCleanupRecordPathV1(directory string) string {
	return filepath.Join(directory, ".wal-rotation.cleanup.json")
}

// LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1 loads the
// restart-recovery tombstone for ownership-sidecar cleanup.
func LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx context.Context, directory string) (ResourceRecoveryTaskConsumerWALRotationCleanupV1, error) {
	var zero ResourceRecoveryTaskConsumerWALRotationCleanupV1
	if ctx == nil { return zero, fmt.Errorf("nil WAL rotation cleanup context") }
	if err := ctx.Err(); err != nil { return zero, err }
	if directory == "" { return zero, fmt.Errorf("empty WAL rotation cleanup directory") }
	file, _, err := openVerifiedRegularWALFileV1(walRotationCleanupRecordPathV1(directory), "WAL rotation cleanup record")
	if err != nil { return zero, err }
	data, readErr := io.ReadAll(io.LimitReader(file, maxWALRotationCleanupRecordBytesV1+1))
	closeErr := file.Close()
	if readErr != nil { return zero, fmt.Errorf("read WAL rotation cleanup record: %w", readErr) }
	if closeErr != nil { return zero, fmt.Errorf("close WAL rotation cleanup record: %w", closeErr) }
	if len(data) > maxWALRotationCleanupRecordBytesV1 { return zero, fmt.Errorf("WAL rotation cleanup record exceeds size limit") }
	if err := rejectDuplicateWALManifestJSONKeysV1(data); err != nil { return zero, fmt.Errorf("validate WAL rotation cleanup JSON keys: %w", err) }
	var record ResourceRecoveryTaskConsumerWALRotationCleanupV1
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil { return zero, fmt.Errorf("decode WAL rotation cleanup record: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return zero, fmt.Errorf("WAL rotation cleanup record contains trailing JSON data") }
	if err := ValidateResourceRecoveryTaskConsumerWALRotationCleanupV1(record); err != nil { return zero, fmt.Errorf("validate WAL rotation cleanup record: %w", err) }
	return record, nil
}

// SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1 durably creates or
// advances one cleanup tombstone. Its identity cannot change after creation.
func closeWALRotationCleanupTempAfterFailureV1(primary error, closeFile func() error) error {
	if closeFile == nil {
		return primary
	}
	if err := closeFile(); err != nil {
		return errors.Join(primary, fmt.Errorf("close WAL rotation cleanup temp file after failure: %w", err))
	}
	return primary
}

func SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationCleanupV1) error {
	return saveFileResourceRecoveryTaskConsumerWALRotationCleanupWithOwnershipOpsV1(
		ctx, directory, next, os.CreateTemp, os.Rename, os.Lstat,
	)
}

func saveFileResourceRecoveryTaskConsumerWALRotationCleanupWithOwnershipOpsV1(
	ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationCleanupV1,
	createTemp func(string, string) (*os.File, error),
	renameFile func(string, string) error,
	lstatFile func(string) (os.FileInfo, error),
) error {
	return saveFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1(
		ctx, directory, next, createTemp, renameFile, lstatFile,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
}

// saveFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1 keeps the
// directory durability boundary injectable for focused tests. Production
// callers always use the real directory sync through the public wrapper.
func saveFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1(
	ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationCleanupV1,
	createTemp func(string, string) (*os.File, error),
	renameFile func(string, string) error,
	lstatFile func(string) (os.FileInfo, error),
	syncDirectory func(string) error,
) (retErr error) {
	if createTemp == nil || renameFile == nil || lstatFile == nil || syncDirectory == nil {
		return fmt.Errorf("WAL rotation cleanup file operations are required")
	}
	if ctx == nil { return fmt.Errorf("nil WAL rotation cleanup context") }
	if err := ctx.Err(); err != nil { return err }
	if directory == "" { return fmt.Errorf("empty WAL rotation cleanup directory") }
	if err := ValidateResourceRecoveryTaskConsumerWALRotationCleanupV1(next); err != nil { return err }
	current, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, directory)
	if err == nil {
		if current.RotationID != next.RotationID || current.TargetGeneration != next.TargetGeneration ||
			current.ActiveFileName != next.ActiveFileName || current.ActiveCreationToken != next.ActiveCreationToken ||
			current.TargetManifestHash != next.TargetManifestHash {
			return fmt.Errorf("WAL rotation cleanup identity is immutable")
		}
		rank := func(p ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1) int {
			if p == ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 { return 1 }
			if p == ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 { return 2 }
			return 0
		}
		if rank(next.Phase) < rank(current.Phase) || rank(next.Phase) > rank(current.Phase)+1 {
			return fmt.Errorf("WAL rotation cleanup phase cannot regress or skip")
		}
	} else if !errors.Is(err, os.ErrNotExist) { return err
	} else if next.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 {
		return fmt.Errorf("initial WAL rotation cleanup phase must be Prepared")
	}
	if err := ctx.Err(); err != nil { return err }
	data, err := json.Marshal(next)
	if err != nil { return fmt.Errorf("encode WAL rotation cleanup record: %w", err) }
	if err := os.MkdirAll(directory, 0700); err != nil { return fmt.Errorf("create WAL rotation cleanup directory: %w", err) }
	temp, err := createTemp(directory, ".wal-rotation.cleanup-*.tmp")
	if err != nil { return fmt.Errorf("create WAL rotation cleanup temp file: %w", err) }
	tempPath := temp.Name()
	tempInfo, err := temp.Stat()
	if err != nil {
		return closeWALRotationCleanupTempAfterFailureV1(
			fmt.Errorf("inspect WAL rotation cleanup temp file: %w", err), temp.Close,
		)
	}
	if !tempInfo.Mode().IsRegular() {
		return closeWALRotationCleanupTempAfterFailureV1(
			fmt.Errorf("WAL rotation cleanup temp file is not regular"), temp.Close,
		)
	}
	renamed := false
	defer func() {
		if !renamed {
			currentInfo, statErr := lstatFile(tempPath)
			if errors.Is(statErr, os.ErrNotExist) { return }
			if statErr != nil {
				retErr = errors.Join(retErr, fmt.Errorf("inspect WAL rotation cleanup temp file during cleanup: %w", statErr))
				return
			}
			if !currentInfo.Mode().IsRegular() || !os.SameFile(tempInfo, currentInfo) {
				retErr = errors.Join(retErr, fmt.Errorf("WAL rotation cleanup temp file ownership changed before cleanup"))
				return
			}
			if cleanupErr := os.Remove(tempPath); cleanupErr != nil {
				retErr = errors.Join(retErr, fmt.Errorf("remove WAL rotation cleanup temp file: %w", cleanupErr))
			}
		}
	}()
	if err := temp.Chmod(0600); err != nil { return closeWALRotationCleanupTempAfterFailureV1(fmt.Errorf("secure WAL rotation cleanup record: %w", err), temp.Close) }
	n, writeErr := temp.Write(data)
	if writeErr != nil { return closeWALRotationCleanupTempAfterFailureV1(fmt.Errorf("write WAL rotation cleanup record: %w", writeErr), temp.Close) }
	if n != len(data) { return closeWALRotationCleanupTempAfterFailureV1(fmt.Errorf("write WAL rotation cleanup record: %w", io.ErrShortWrite), temp.Close) }
	if err := temp.Sync(); err != nil { return closeWALRotationCleanupTempAfterFailureV1(fmt.Errorf("sync WAL rotation cleanup record: %w", err), temp.Close) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close WAL rotation cleanup record: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	currentInfo, err := lstatFile(tempPath)
	if err != nil {
		return fmt.Errorf("verify WAL rotation cleanup temp ownership before publication: %w", err)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(tempInfo, currentInfo) {
		return fmt.Errorf("WAL rotation cleanup temp file ownership changed before publication")
	}
	if err := renameFile(tempPath, walRotationCleanupRecordPathV1(directory)); err != nil { return fmt.Errorf("publish WAL rotation cleanup record: %w", err) }
	renamed = true
	if err := syncDirectory(directory); err != nil {
		return fmt.Errorf("%w: sync WAL rotation cleanup directory: %w", ErrResourceRecoveryTaskConsumerWALRotationCleanupDurabilityUncertainV1, err)
	}
	return nil
}

func sameWALRotationCleanupIdentityV1(a, b ResourceRecoveryTaskConsumerWALRotationCleanupV1) bool {
	return a.RotationID == b.RotationID &&
		a.TargetGeneration == b.TargetGeneration &&
		a.ActiveFileName == b.ActiveFileName &&
		a.ActiveCreationToken == b.ActiveCreationToken &&
		a.TargetManifestHash == b.TargetManifestHash
}

// prepareWALRotationCleanupForCommittedIntentV1 durably transfers the
// committed rotation's ownership proof into an independent cleanup tombstone.
// The tombstone is installed before the rotation intent can be unlinked.
func prepareWALRotationCleanupForCommittedIntentV1(
	ctx context.Context,
	directory string,
	intent ResourceRecoveryTaskConsumerWALRotationIntentV1,
	manifest ResourceRecoveryTaskConsumerWALManifestV1,
) error {
	return prepareWALRotationCleanupForCommittedIntentWithSaveV1(
		ctx, directory, intent, manifest, SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1,
	)
}

// prepareWALRotationCleanupForCommittedIntentWithSaveV1 separates validation
// and ownership transfer from the final record publication operation.
func prepareWALRotationCleanupForCommittedIntentWithSaveV1(
	ctx context.Context,
	directory string,
	intent ResourceRecoveryTaskConsumerWALRotationIntentV1,
	manifest ResourceRecoveryTaskConsumerWALManifestV1,
	save func(context.Context, string, ResourceRecoveryTaskConsumerWALRotationCleanupV1) error,
) error {
	if save == nil { return fmt.Errorf("nil WAL rotation cleanup record saver") }
	if ctx == nil { return fmt.Errorf("nil WAL rotation cleanup preparation context") }
	if err := ctx.Err(); err != nil { return err }
	if intent.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 {
		return fmt.Errorf("cannot prepare ownership cleanup for an uncommitted rotation")
	}
	if intent.ActiveCreationToken == "" {
		// Legacy rotations did not carry an ownership token and therefore
		// cannot safely authorize deletion of a sidecar.
		return nil
	}
	if intent.TargetManifestHash == ([32]byte{}) {
		return fmt.Errorf("token-bound rotation has no target Manifest digest; refusing cleanup preparation")
	}
	if !walManifestMatchesRotationIntentTargetV1(manifest, intent) {
		return fmt.Errorf("authoritative Manifest does not match committed rotation cleanup identity")
	}
	digest, err := WALManifestDigestV1(manifest)
	if err != nil { return fmt.Errorf("digest authoritative Manifest for cleanup tombstone: %w", err) }
	if digest != intent.TargetManifestHash {
		return fmt.Errorf("authoritative Manifest digest differs from committed rotation; refusing cleanup preparation")
	}
	next := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
		Version: walRotationCleanupRecordVersionV1,
		RotationID: intent.RotationID,
		Phase: ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1,
		TargetGeneration: intent.TargetGeneration,
		ActiveFileName: intent.NextActiveFileName,
		ActiveCreationToken: intent.ActiveCreationToken,
		TargetManifestHash: intent.TargetManifestHash,
	}
	// An existing matching tombstone is authoritative even if the sidecar
	// has already been unlinked: that is the expected crash-replay window
	// between unlink and phase advancement.
	current, loadErr := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, directory)
	if loadErr == nil {
		if !sameWALRotationCleanupIdentityV1(current, next) {
			return fmt.Errorf("another WAL rotation cleanup tombstone is still pending")
		}
		return nil
	}
	if !errors.Is(loadErr, os.ErrNotExist) { return fmt.Errorf("load existing WAL rotation cleanup tombstone: %w", loadErr) }
	if err := verifyWALActiveCreationOwnerV1(directory, intent.NextActiveFileName, intent.ActiveCreationToken); err != nil {
		return fmt.Errorf("verify ownership proof before cleanup tombstone: %w", err)
	}
	if err := save(ctx, directory, next); err != nil {
		return fmt.Errorf("persist ownership cleanup tombstone before intent retirement: %w", err)
	}
	return nil
}


// RunFileResourceRecoveryTaskConsumerWALRotationCleanupV1 executes the
// ownership-sidecar unlink represented by the durable cleanup tombstone.
// It uses the same lifecycle lock order as rotation/recovery/retirement:
// retention fence -> reader gate -> rotation lock.
// validateWALRotationCleanupManifestBindingV1 verifies that the authoritative
// Manifest is exactly the one authorized by the durable cleanup tombstone.
// Keep this check pure so its mismatch cases can be tested without acquiring
// lifecycle locks or performing filesystem synchronization.
func validateWALRotationCleanupManifestBindingV1(
	manifest ResourceRecoveryTaskConsumerWALManifestV1,
	record ResourceRecoveryTaskConsumerWALRotationCleanupV1,
) error {
	if manifest.Generation != record.TargetGeneration || manifest.ActiveFileName != record.ActiveFileName {
		return fmt.Errorf("authoritative Manifest identity differs from cleanup tombstone; refusing sidecar unlink")
	}
	digest, err := WALManifestDigestV1(manifest)
	if err != nil {
		return fmt.Errorf("digest authoritative Manifest for WAL rotation cleanup: %w", err)
	}
	if digest != record.TargetManifestHash {
		return fmt.Errorf("authoritative Manifest digest differs from cleanup tombstone; refusing sidecar unlink")
	}
	return nil
}

func RunFileResourceRecoveryTaskConsumerWALRotationCleanupV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) error {
	return runFileResourceRecoveryTaskConsumerWALRotationCleanupWithDirectorySyncV1(
		ctx, directory, store, syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
}

// walRotationCleanupLifecycleLockOpsV1 keeps the three lifecycle lock
// acquisitions injectable without changing the production lock ordering.
type walRotationCleanupLifecycleLockOpsV1 struct {
	acquireRetentionFence func(string) (*fileResourceRecoveryTaskConsumerWALLockV1, error)
	acquireReaderGate func(string) (*FileResourceRecoveryTaskConsumerWALReaderGateV1, error)
	acquireRotationLock func(string) (*fileResourceRecoveryTaskConsumerWALLockV1, error)
}

func defaultWALRotationCleanupLifecycleLockOpsV1() walRotationCleanupLifecycleLockOpsV1 {
	return walRotationCleanupLifecycleLockOpsV1{
		acquireRetentionFence: AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1,
		acquireReaderGate: AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1,
		acquireRotationLock: func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
			return acquireFileResourceRecoveryTaskConsumerWALLockV1(filepath.Join(directory, ".wal-rotation.lock"))
		},
	}
}

// runFileResourceRecoveryTaskConsumerWALRotationCleanupWithDirectorySyncV1
// keeps the directory durability boundary injectable for focused tests.
func runFileResourceRecoveryTaskConsumerWALRotationCleanupWithDirectorySyncV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	syncDirectory func(string) error,
) error {
	return runFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1(
		ctx, directory, store, syncDirectory, defaultWALRotationCleanupLifecycleLockOpsV1(),
	)
}

// runFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1 allows
// platform-specific tests to isolate directory-sync latency in both the
// cleanup phase transition and the lifecycle lock sidecars. File contents,
// file syncs, inode checks, lock ordering, and ownership validation remain
// unchanged.
func runFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	syncDirectory func(string) error,
	lockOps walRotationCleanupLifecycleLockOpsV1,
) (retErr error) {
	if syncDirectory == nil { return fmt.Errorf("nil WAL rotation cleanup directory sync") }
	if lockOps.acquireRetentionFence == nil || lockOps.acquireReaderGate == nil || lockOps.acquireRotationLock == nil {
		return fmt.Errorf("incomplete WAL rotation cleanup lifecycle lock operations")
	}
	if ctx == nil { return fmt.Errorf("nil WAL rotation cleanup executor context") }
	if err := ctx.Err(); err != nil { return err }
	if directory == "" || store == nil { return fmt.Errorf("WAL rotation cleanup directory and Manifest store are required") }
	absolute, err := filepath.Abs(directory)
	if err != nil { return fmt.Errorf("resolve WAL rotation cleanup directory: %w", err) }
	if filepath.Clean(filepath.Dir(store.path)) != filepath.Clean(absolute) {
		return fmt.Errorf("WAL rotation cleanup directory must match Manifest directory")
	}

	fence, err := lockOps.acquireRetentionFence(absolute)
	if err != nil { return fmt.Errorf("acquire WAL retention fence for rotation cleanup: %w", err) }
	fenceHeld := true
	releaseFence := func() error { if !fenceHeld { return nil }; fenceHeld=false; return fence.release() }
	defer func(){ if e:=releaseFence(); e!=nil { retErr=errors.Join(retErr,fmt.Errorf("release WAL retention fence after rotation cleanup: %w",e)) } }()

	readerGate, err := lockOps.acquireReaderGate(absolute)
	if err != nil { return fmt.Errorf("acquire WAL reader gate for rotation cleanup: %w", err) }
	readerGateHeld := true
	releaseReaderGate := func() error { if !readerGateHeld { return nil }; readerGateHeld=false; return readerGate.Release() }
	defer func(){ if e:=releaseReaderGate(); e!=nil { retErr=errors.Join(retErr,fmt.Errorf("release WAL reader gate after rotation cleanup: %w",e)) } }()
	readers, err := readerGate.ReaderCount()
	if err != nil { return fmt.Errorf("count WAL readers before rotation cleanup: %w", err) }
	if readers != 0 { return fmt.Errorf("%w: %d", ErrResourceRecoveryTaskConsumerWALActiveReadersV1, readers) }

	lock, err := lockOps.acquireRotationLock(absolute)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return fmt.Errorf("WAL rotation is active; ownership cleanup refused: %w", err) }
		return fmt.Errorf("acquire WAL rotation lock for ownership cleanup: %w", err)
	}
	lockHeld := true
	releaseLock := func() error { if !lockHeld { return nil }; lockHeld=false; return lock.release() }
	defer func(){ if e:=releaseLock(); e!=nil { retErr=errors.Join(retErr,fmt.Errorf("release WAL rotation lock after cleanup: %w",e)) } }()

	if err := ctx.Err(); err != nil { return err }
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, absolute)
	if err != nil { return fmt.Errorf("load durable WAL rotation cleanup tombstone: %w", err) }
	manifest, err := store.Load(ctx)
	if err != nil { return fmt.Errorf("load authoritative Manifest for WAL rotation cleanup: %w", err) }
	if err := validateWALRotationCleanupManifestBindingV1(manifest, record); err != nil {
		return err
	}
	ownerPath, err := walActiveCreationOwnerPathV1(absolute, record.ActiveFileName)
	if err != nil { return fmt.Errorf("resolve WAL ownership sidecar path: %w", err) }

	switch record.Phase {
	case ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1:
		if err := ctx.Err(); err != nil { return err }
		// Recheck both token bytes and inode identity immediately before
		// unlink. The lifecycle locks serialize all cooperating WAL actors.
		if _, err := removeVerifiedWALActiveCreationOwnerV1(absolute, record.ActiveFileName, record.ActiveCreationToken); err != nil {
			return fmt.Errorf("remove verified WAL ownership sidecar: %w", err)
		}
		// If the sidecar is already absent, this is the crash-replay window
		// after unlink and before phase advancement. The tombstone is the
		// durable authority for completing the directory barrier.
		if err := syncDirectory(absolute); err != nil {
			return fmt.Errorf("%w: sync WAL directory after ownership sidecar unlink: %w", ErrResourceRecoveryTaskConsumerWALRotationCleanupDurabilityUncertainV1, err)
		}
		record.Phase = ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1
		if err := SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, absolute, record); err != nil {
			return fmt.Errorf("ownership sidecar is absent but cleanup phase update failed; retry executor: %w", err)
		}
		return nil

	case ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1:
		// A sidecar reappearing after the durable removal phase is an
		// unexpected ownership artifact. Never delete it on a replay.
		if _, err := os.Lstat(ownerPath); err == nil {
			return fmt.Errorf("ownership sidecar reappeared after SidecarRemoved; refusing to delete an unproven file")
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect ownership sidecar after SidecarRemoved: %w", err)
		}
		return syncDirectory(absolute)

	default:
		return fmt.Errorf("unsupported WAL rotation cleanup phase %q", record.Phase)
	}
}


// verifyWALRotationIntentOwnershipOrCompletedCleanupV1 accepts either the
// original token-bound sidecar or the exact durable SidecarRemoved tombstone.
// It never treats a missing sidecar alone as proof of successful cleanup.
func verifyWALRotationIntentOwnershipOrCompletedCleanupV1(
	ctx context.Context,
	directory string,
	intent ResourceRecoveryTaskConsumerWALRotationIntentV1,
) error {
	if intent.ActiveCreationToken == "" { return nil }
	record, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, directory)
	if err == nil {
		expected := ResourceRecoveryTaskConsumerWALRotationCleanupV1{
			Version: walRotationCleanupRecordVersionV1,
			RotationID: intent.RotationID,
			Phase: record.Phase,
			TargetGeneration: intent.TargetGeneration,
			ActiveFileName: intent.NextActiveFileName,
			ActiveCreationToken: intent.ActiveCreationToken,
			TargetManifestHash: intent.TargetManifestHash,
		}
		if !sameWALRotationCleanupIdentityV1(record, expected) {
			return fmt.Errorf("cleanup tombstone does not belong to the committed rotation intent")
		}
		if record.Phase == ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
			ownerPath, pathErr := walActiveCreationOwnerPathV1(directory, record.ActiveFileName)
			if pathErr != nil { return pathErr }
			if _, statErr := os.Lstat(ownerPath); statErr == nil {
				return fmt.Errorf("ownership sidecar reappeared after durable SidecarRemoved phase")
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("inspect ownership sidecar after durable cleanup: %w", statErr)
			}
			return nil
		}
		return verifyWALActiveCreationOwnerV1(directory, intent.NextActiveFileName, intent.ActiveCreationToken)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load cleanup tombstone while verifying rotation ownership: %w", err)
	}
	return verifyWALActiveCreationOwnerV1(directory, intent.NextActiveFileName, intent.ActiveCreationToken)
}


var ErrResourceRecoveryTaskConsumerWALRotationCleanupRetirementDurabilityUncertainV1 = errors.New("WAL rotation cleanup tombstone retirement durability is uncertain")

// walRotationCleanupRetirementOpsV1 makes unlink and directory-sync
// boundaries injectable for deterministic durability-failure tests.
type walRotationCleanupRetirementOpsV1 struct {
	remove        func(string) error
	syncDir       func(string) error
	loadRecord    func(context.Context, string) (ResourceRecoveryTaskConsumerWALRotationCleanupV1, error)
	loadManifest  func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error)
}

func defaultWALRotationCleanupRetirementOpsV1() walRotationCleanupRetirementOpsV1 {
	return walRotationCleanupRetirementOpsV1{
		remove:  os.Remove,
		syncDir: syncResourceRecoveryTaskConsumerWALDirectoryV1,
	}
}

// retireCompletedWALRotationCleanupUnderLifecycleLocksV1 removes a completed
// tombstone only after the sidecar absence and exact target Manifest are
// revalidated. The caller must hold retention, reader-gate, and rotation locks.
func retireCompletedWALRotationCleanupUnderLifecycleLocksV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) error {
	return retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(
		ctx, directory, store, defaultWALRotationCleanupRetirementOpsV1(),
	)
}

// retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1 keeps the
// filesystem boundaries injectable for deterministic durability-failure tests.
func retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	ops walRotationCleanupRetirementOpsV1,
) error {
	if ctx == nil { return fmt.Errorf("nil WAL cleanup retirement context") }
	if err := ctx.Err(); err != nil { return err }
	if ops.remove == nil || ops.syncDir == nil { return fmt.Errorf("incomplete WAL cleanup retirement filesystem operations") }

	recordPath := walRotationCleanupRecordPathV1(directory)
	recordInfo, identityErr := os.Lstat(recordPath)
	if identityErr != nil && !errors.Is(identityErr, os.ErrNotExist) {
		return fmt.Errorf("inspect WAL cleanup tombstone before retirement: %w", identityErr)
	}
	loadRecord := ops.loadRecord
	if loadRecord == nil {
		loadRecord = LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1
	}
	record, err := loadRecord(ctx, directory)
	if errors.Is(err, os.ErrNotExist) {
		// Absence is not enough after an earlier unlink whose directory sync
		// may have failed. Re-sync on every absent replay to establish the
		// durable terminal state before reporting success.
		if err := ops.syncDir(directory); err != nil {
			return fmt.Errorf("%w: confirm absent WAL cleanup tombstone is durable: %w", ErrResourceRecoveryTaskConsumerWALRotationCleanupRetirementDurabilityUncertainV1, err)
		}
		return nil
	}
	if err != nil { return fmt.Errorf("load WAL cleanup tombstone for retirement: %w", err) }
	if recordInfo == nil || !recordInfo.Mode().IsRegular() {
		return fmt.Errorf("WAL cleanup tombstone is not the opened regular-file candidate; refusing retirement")
	}
	currentInfo, inspectErr := os.Lstat(recordPath)
	if inspectErr != nil {
		return fmt.Errorf("revalidate WAL cleanup tombstone after load: %w", inspectErr)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(recordInfo, currentInfo) {
		return fmt.Errorf("WAL cleanup tombstone identity changed during load; refusing retirement")
	}
	if record.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 {
		return fmt.Errorf("cannot retire WAL cleanup tombstone before SidecarRemoved")
	}
	if store == nil { return fmt.Errorf("nil WAL manifest store for cleanup retirement") }
	loadManifest := ops.loadManifest
	if loadManifest == nil {
		loadManifest = func(loadCtx context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
			return store.Load(loadCtx)
		}
	}
	manifest, err := loadManifest(ctx)
	if err != nil { return fmt.Errorf("load authoritative Manifest before cleanup tombstone retirement: %w", err) }
	if manifest.Generation != record.TargetGeneration || manifest.ActiveFileName != record.ActiveFileName {
		return fmt.Errorf("Manifest identity differs from completed cleanup tombstone; refusing retirement")
	}
	digest, err := WALManifestDigestV1(manifest)
	if err != nil { return fmt.Errorf("digest Manifest before cleanup tombstone retirement: %w", err) }
	if digest != record.TargetManifestHash {
		return fmt.Errorf("Manifest digest differs from completed cleanup tombstone; refusing retirement")
	}
	ownerPath, err := walActiveCreationOwnerPathV1(directory, record.ActiveFileName)
	if err != nil { return err }
	if _, err := os.Lstat(ownerPath); err == nil {
		return fmt.Errorf("ownership sidecar reappeared; refusing cleanup tombstone retirement")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect ownership sidecar before tombstone retirement: %w", err)
	}
	if err := ops.syncDir(directory); err != nil {
		return fmt.Errorf("%w: sync WAL directory before tombstone retirement: %w", ErrResourceRecoveryTaskConsumerWALRotationCleanupRetirementDurabilityUncertainV1, err)
	}
	if err := ctx.Err(); err != nil { return err }
	// The directory-sync callback is an external boundary. Revalidate the
	// tombstone inode immediately before unlink so a replaced pathname is
	// never retired as if it were the record we validated above.
	currentInfo, inspectErr = os.Lstat(recordPath)
	if inspectErr != nil {
		return fmt.Errorf("revalidate WAL cleanup tombstone before unlink: %w", inspectErr)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(recordInfo, currentInfo) {
		return fmt.Errorf("WAL cleanup tombstone identity changed before unlink; refusing retirement")
	}
	if err := ops.remove(recordPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("unlink completed WAL cleanup tombstone: %w", err)
	}
	if err := ops.syncDir(directory); err != nil {
		return fmt.Errorf("%w: sync WAL directory after tombstone retirement: %w", ErrResourceRecoveryTaskConsumerWALRotationCleanupRetirementDurabilityUncertainV1, err)
	}
	return nil
}
