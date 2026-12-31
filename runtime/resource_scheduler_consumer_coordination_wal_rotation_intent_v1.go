package runtime

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	resourceRecoveryTaskConsumerWALRotationIntentVersionV1 = 1
	// Rotation intents contain one segment descriptor and are intentionally
	// small. Bound reads before JSON token validation to avoid unbounded memory.
	maxWALRotationIntentBytesV1 = 1 << 20
)

type ResourceRecoveryTaskConsumerWALRotationPhaseV1 string

const (
	ResourceRecoveryTaskConsumerWALRotationPreparedV1 ResourceRecoveryTaskConsumerWALRotationPhaseV1 = "prepared"
	ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1 ResourceRecoveryTaskConsumerWALRotationPhaseV1 = "active_created"
	ResourceRecoveryTaskConsumerWALRotationCommittedV1 ResourceRecoveryTaskConsumerWALRotationPhaseV1 = "committed"
)

// ResourceRecoveryTaskConsumerWALRotationIntentV1 is durable provenance for
// one rotation attempt. The manifest remains authoritative; this record only
// describes the exact transition the coordinator intended to perform.
type ResourceRecoveryTaskConsumerWALRotationIntentV1 struct {
	Version int `json:"version"`
	RotationID string `json:"rotation_id"`
	Phase ResourceRecoveryTaskConsumerWALRotationPhaseV1 `json:"phase"`
	SourceGeneration uint64 `json:"source_generation"`
	TargetGeneration uint64 `json:"target_generation"`
	Sealed ResourceRecoveryTaskConsumerWALSegmentV1 `json:"sealed_segment"`
	SourceManifestHash [32]byte `json:"source_manifest_hash,omitempty"`
	TargetManifestHash [32]byte `json:"target_manifest_hash,omitempty"`
	NextActiveSegmentID string `json:"next_active_segment_id"`
	NextActiveFileName string `json:"next_active_file_name"`
	// ActiveCreationToken binds the replacement active file to this rotation.
	// Empty is accepted for legacy intents and never authorizes cleanup.
	ActiveCreationToken string `json:"active_creation_token,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func ValidateResourceRecoveryTaskConsumerWALRotationIntentV1(intent ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
	if intent.Version != resourceRecoveryTaskConsumerWALRotationIntentVersionV1 { return fmt.Errorf("unsupported WAL rotation intent version %d", intent.Version) }
	if intent.RotationID == "" || strings.ContainsAny(intent.RotationID, "/\\\\") || intent.RotationID == "." || intent.RotationID == ".." { return fmt.Errorf("invalid WAL rotation ID") }
	if intent.SourceGeneration == ^uint64(0) || intent.TargetGeneration != intent.SourceGeneration+1 { return fmt.Errorf("WAL rotation intent generations must be consecutive") }
	if intent.NextActiveSegmentID == "" || strings.ContainsAny(intent.NextActiveSegmentID, "/\\\\") || intent.NextActiveSegmentID == "." || intent.NextActiveSegmentID == ".." { return fmt.Errorf("invalid next active WAL segment ID") }
	if intent.NextActiveFileName == "" || filepath.Base(intent.NextActiveFileName) != intent.NextActiveFileName || strings.ContainsAny(intent.NextActiveFileName, "/\\\\") || intent.NextActiveFileName == "." || intent.NextActiveFileName == ".." { return fmt.Errorf("invalid next active WAL filename") }
	if intent.ActiveCreationToken != "" {
		decoded, err := hex.DecodeString(intent.ActiveCreationToken)
		if err != nil || len(decoded) != 32 || intent.ActiveCreationToken != strings.ToLower(intent.ActiveCreationToken) {
			return fmt.Errorf("invalid replacement active creation token")
		}
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(ResourceRecoveryTaskConsumerWALManifestV1{Version:resourceRecoveryTaskConsumerWALManifestVersionV1, Segments:[]ResourceRecoveryTaskConsumerWALSegmentV1{intent.Sealed}}); err != nil { return fmt.Errorf("invalid sealed WAL intent metadata: %w", err) }
	if intent.Sealed.ID == intent.NextActiveSegmentID || intent.Sealed.FileName == intent.NextActiveFileName { return fmt.Errorf("sealed and replacement active WAL identities must differ") }
	if intent.Sealed.LastSequence == ^uint64(0) { return fmt.Errorf("sealed WAL sequence is exhausted") }
	if (intent.SourceManifestHash == ([32]byte{})) != (intent.TargetManifestHash == ([32]byte{})) {
		return fmt.Errorf("WAL rotation intent has incomplete manifest digest binding")
	}
	if intent.CreatedAt.IsZero() || intent.UpdatedAt.IsZero() || intent.UpdatedAt.Before(intent.CreatedAt) { return fmt.Errorf("invalid WAL rotation intent timestamps") }
	switch intent.Phase {
	case ResourceRecoveryTaskConsumerWALRotationPreparedV1, ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1, ResourceRecoveryTaskConsumerWALRotationCommittedV1:
	default: return fmt.Errorf("invalid WAL rotation intent phase %q", intent.Phase)
	}
	return nil
}

// newWALActiveCreationTokenV1 creates an unguessable ownership token for one
// replacement active file. The token is persisted in the Prepared intent
// before the ownership sidecar is installed.
func newWALActiveCreationTokenV1() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", fmt.Errorf("generate WAL active creation token: %w", err) }
	return hex.EncodeToString(raw[:]), nil
}

func equalResourceRecoveryTaskConsumerWALSegmentV1(a, b ResourceRecoveryTaskConsumerWALSegmentV1) bool {
	return a.ID == b.ID && a.FileName == b.FileName && a.FirstSequence == b.FirstSequence &&
		a.LastSequence == b.LastSequence && a.FrameCount == b.FrameCount && a.ByteSize == b.ByteSize &&
		a.SHA256 == b.SHA256 && a.SealedAt.Equal(b.SealedAt)
}

// nextWALRotationIntentUpdatedAtV1 prevents wall-clock rollback from making
// a valid recovery transition violate the durable intent's monotonic timestamp.
// Equal timestamps are permitted; phase ordering remains the primary state order.
func nextWALRotationIntentUpdatedAtV1(previous, now time.Time) time.Time {
	if now.Before(previous) {
		return previous.UTC()
	}
	return now.UTC()
}

func walRotationIntentPhaseRankV1(phase ResourceRecoveryTaskConsumerWALRotationPhaseV1) int {
	switch phase {
	case ResourceRecoveryTaskConsumerWALRotationPreparedV1: return 1
	case ResourceRecoveryTaskConsumerWALRotationActiveCreatedV1: return 2
	case ResourceRecoveryTaskConsumerWALRotationCommittedV1: return 3
	default: return 0
	}
}

// LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1 reads and validates
// the durable rotation intent. os.ErrNotExist means no interrupted rotation.
func LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx context.Context, directory string) (ResourceRecoveryTaskConsumerWALRotationIntentV1, error) {
	var zero ResourceRecoveryTaskConsumerWALRotationIntentV1
	if ctx == nil { return zero, fmt.Errorf("nil WAL rotation intent context") }
	if err := ctx.Err(); err != nil { return zero, err }
	if directory == "" { return zero, fmt.Errorf("empty WAL rotation intent directory") }
	path := filepath.Join(directory, ".wal-rotation.intent.json")
	file, _, err := openVerifiedRegularWALFileV1(path, "WAL rotation intent")
	if err != nil { return zero, err }
	data, readErr := io.ReadAll(io.LimitReader(file, maxWALRotationIntentBytesV1+1))
	closeErr := file.Close()
	if readErr != nil { return zero, fmt.Errorf("read WAL rotation intent: %w", readErr) }
	if closeErr != nil { return zero, fmt.Errorf("close WAL rotation intent: %w", closeErr) }
	if len(data) > maxWALRotationIntentBytesV1 {
		return zero, fmt.Errorf("WAL rotation intent exceeds %d-byte limit", maxWALRotationIntentBytesV1)
	}
	// Durable identity fields must have one unambiguous JSON representation.
	// encoding/json otherwise accepts duplicate keys with last-value-wins semantics.
	if err := rejectDuplicateWALManifestJSONKeysV1(data); err != nil {
		return zero, fmt.Errorf("validate WAL rotation intent JSON keys: %w", err)
	}
	var intent ResourceRecoveryTaskConsumerWALRotationIntentV1
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&intent); err != nil { return zero, fmt.Errorf("decode WAL rotation intent: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return zero, fmt.Errorf("WAL rotation intent contains trailing JSON data") }
	if err := ValidateResourceRecoveryTaskConsumerWALRotationIntentV1(intent); err != nil { return zero, fmt.Errorf("validate WAL rotation intent: %w", err) }
	return intent, nil
}

var ErrResourceRecoveryTaskConsumerWALRotationIntentDurabilityUncertainV1 = errors.New("WAL rotation intent installed but directory durability is uncertain")
var ErrResourceRecoveryTaskConsumerWALRotationIntentClearDurabilityUncertainV1 = errors.New("WAL rotation intent removed but directory durability is uncertain")

type walRotationIntentTempFileV1 interface {
	Name() string
	Stat() (os.FileInfo, error)
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}
type walRotationIntentDirectoryV1 interface { Sync() error; Close() error }
type walRotationIntentFileOpsV1 struct {
	createTemp func(string, string) (walRotationIntentTempFileV1, error)
	rename func(string, string) error
	remove func(string) error
	openDir func(string) (walRotationIntentDirectoryV1, error)
	loadIntent func(context.Context, string) (ResourceRecoveryTaskConsumerWALRotationIntentV1, error)
	loadManifest func(context.Context, *FileResourceRecoveryTaskConsumerWALManifestStoreV1) (ResourceRecoveryTaskConsumerWALManifestV1, error)
}
func defaultWALRotationIntentFileOpsV1() walRotationIntentFileOpsV1 {
	return walRotationIntentFileOpsV1{
		createTemp: func(dir, pattern string) (walRotationIntentTempFileV1, error) { return os.CreateTemp(dir, pattern) },
		rename: os.Rename, remove: os.Remove,
		openDir: func(dir string) (walRotationIntentDirectoryV1, error) { return os.Open(dir) },
		loadIntent: LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1,
		loadManifest: func(ctx context.Context, store *FileResourceRecoveryTaskConsumerWALManifestStoreV1) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
			return store.Load(ctx)
		},
	}
}


func closeWALRotationIntentTempAfterFailureV1(primary error, close func() error) error {
	if close == nil { return primary }
	if closeErr := close(); closeErr != nil {
		return errors.Join(primary, fmt.Errorf("close WAL rotation intent temp file after failure: %w", closeErr))
	}
	return primary
}

// SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1 durably advances a
// single intent. Callers must hold .wal-rotation.lock for the entire
// read/modify/write transaction; phase regression and identity changes fail.
func SaveFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationIntentV1) error {
	return saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, directory, next, defaultWALRotationIntentFileOpsV1())
}

func saveFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationIntentV1, ops walRotationIntentFileOpsV1) (retErr error) {
	if ctx == nil { return fmt.Errorf("nil WAL rotation intent context") }
	if err := ctx.Err(); err != nil { return err }
	if directory == "" { return fmt.Errorf("empty WAL rotation intent directory") }
	if err := ValidateResourceRecoveryTaskConsumerWALRotationIntentV1(next); err != nil { return err }
	path := filepath.Join(directory, ".wal-rotation.intent.json")
	loadIntent := ops.loadIntent
	if loadIntent == nil {
		loadIntent = LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1
	}
	current, err := loadIntent(ctx, directory)
	retryDirectoryDurabilityOnly := false
	if err == nil {
		if current.RotationID != next.RotationID || current.SourceGeneration != next.SourceGeneration || current.TargetGeneration != next.TargetGeneration ||
			!equalResourceRecoveryTaskConsumerWALSegmentV1(current.Sealed, next.Sealed) ||
			current.SourceManifestHash != next.SourceManifestHash || current.TargetManifestHash != next.TargetManifestHash ||
			current.NextActiveSegmentID != next.NextActiveSegmentID || current.NextActiveFileName != next.NextActiveFileName || current.ActiveCreationToken != next.ActiveCreationToken || !current.CreatedAt.Equal(next.CreatedAt) {
			return fmt.Errorf("WAL rotation intent identity is immutable")
		}
		if walRotationIntentPhaseRankV1(next.Phase) < walRotationIntentPhaseRankV1(current.Phase) { return fmt.Errorf("WAL rotation intent phase cannot move backwards") }
		currentRank := walRotationIntentPhaseRankV1(current.Phase)
		nextRank := walRotationIntentPhaseRankV1(next.Phase)
		if nextRank > currentRank+1 { return fmt.Errorf("WAL rotation intent phase cannot skip a durable stage") }
		if next.UpdatedAt.Before(current.UpdatedAt) {
			return fmt.Errorf("WAL rotation intent update timestamp cannot move backwards")
		}
		// An exact retry after a directory-sync uncertainty must sync the
		// already-visible directory entry, not replace the same file again.
		// Re-publishing is unnecessary and can fail on platforms whose rename
		// replacement semantics differ; the original rename was the visibility
		// point, and this retry exists solely to complete its durability barrier.
		if nextRank == currentRank {
			if !next.UpdatedAt.Equal(current.UpdatedAt) {
				return fmt.Errorf("WAL rotation intent timestamp may change only when advancing phase")
			}
			retryDirectoryDurabilityOnly = true
		}
	} else if errors.Is(err, os.ErrNotExist) {
		// A newly published intent is the durable start of the protocol.
		// Later phases are only valid after their preceding stage has been
		// recorded; otherwise recovery could mistake an unproven replacement
		// active file or target manifest for a completed transition.
		if next.Phase != ResourceRecoveryTaskConsumerWALRotationPreparedV1 {
			return fmt.Errorf("initial WAL rotation intent phase must be Prepared, got %q", next.Phase)
		}
	} else {
		return err
	}
	if err := ctx.Err(); err != nil { return err }
	if retryDirectoryDurabilityOnly {
		if ops.openDir == nil { return fmt.Errorf("WAL rotation intent directory opener is not configured") }
		dir, err := ops.openDir(directory)
		if err != nil {
			return fmt.Errorf("%w: open WAL rotation intent directory for retry: %w", ErrResourceRecoveryTaskConsumerWALRotationIntentDurabilityUncertainV1, err)
		}
		syncErr := directorySyncError(dir.Sync())
		closeErr := dir.Close()
		if isDirectorySyncUnsupported(syncErr) { syncErr = nil }
		if syncErr != nil { syncErr = fmt.Errorf("sync WAL rotation intent directory on retry: %w", syncErr) }
		if closeErr != nil { closeErr = fmt.Errorf("close WAL rotation intent directory on retry: %w", closeErr) }
		if err := errors.Join(syncErr, closeErr); err != nil {
			return fmt.Errorf("%w: %w", ErrResourceRecoveryTaskConsumerWALRotationIntentDurabilityUncertainV1, err)
		}
		return nil
	}
	data, err := json.Marshal(next)
	if err != nil { return fmt.Errorf("encode WAL rotation intent: %w", err) }
	if err := os.MkdirAll(directory, 0700); err != nil { return fmt.Errorf("create WAL rotation intent directory: %w", err) }
	if ops.createTemp == nil || ops.rename == nil || ops.remove == nil || ops.openDir == nil { return fmt.Errorf("WAL rotation intent file operations are not fully configured") }
	temp, err := ops.createTemp(directory, ".wal-rotation.intent-*.tmp")
	if err != nil { return fmt.Errorf("create WAL rotation intent temp file: %w", err) }
	tempPath := temp.Name()
	if tempPath == "" || filepath.Clean(filepath.Dir(tempPath)) != filepath.Clean(directory) || filepath.Clean(tempPath) == filepath.Clean(path) {
		return closeWALRotationIntentTempAfterFailureV1(
			fmt.Errorf("temporary WAL rotation intent path %q is empty, outside its directory, or aliases the destination", tempPath),
			temp.Close,
		)
	}
	openedInfo, statErr := temp.Stat()
	if statErr != nil {
		return closeWALRotationIntentTempAfterFailureV1(fmt.Errorf("stat opened WAL rotation intent temp file: %w", statErr), temp.Close)
	}
	if !openedInfo.Mode().IsRegular() {
		return closeWALRotationIntentTempAfterFailureV1(fmt.Errorf("WAL rotation intent temp file is not regular"), temp.Close)
	}
	renamed := false
	defer func() {
		if renamed { return }
		currentInfo, inspectErr := os.Lstat(tempPath)
		if errors.Is(inspectErr, os.ErrNotExist) { return }
		if inspectErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("inspect WAL rotation intent temp file during cleanup: %w", inspectErr))
			return
		}
		if !currentInfo.Mode().IsRegular() || !os.SameFile(openedInfo, currentInfo) {
			retErr = errors.Join(retErr, fmt.Errorf("WAL rotation intent temp file identity changed; refusing cleanup"))
			return
		}
		if cleanupErr := ops.remove(tempPath); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
			retErr = errors.Join(retErr, fmt.Errorf("remove WAL rotation intent temp file: %w", cleanupErr))
		}
	}()
	currentInfo, err := os.Lstat(tempPath)
	if err != nil {
		return closeWALRotationIntentTempAfterFailureV1(fmt.Errorf("inspect WAL rotation intent temp path: %w", err), temp.Close)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(openedInfo, currentInfo) {
		return closeWALRotationIntentTempAfterFailureV1(fmt.Errorf("WAL rotation intent temp file identity changed before write"), temp.Close)
	}
	if err := temp.Chmod(0600); err != nil { return closeWALRotationIntentTempAfterFailureV1(fmt.Errorf("secure WAL rotation intent: %w", err), temp.Close) }
	n, writeErr := temp.Write(data)
	if writeErr != nil { return closeWALRotationIntentTempAfterFailureV1(fmt.Errorf("write WAL rotation intent: %w", writeErr), temp.Close) }
	if n != len(data) { return closeWALRotationIntentTempAfterFailureV1(fmt.Errorf("write WAL rotation intent: %w", io.ErrShortWrite), temp.Close) }
	if err := temp.Sync(); err != nil { return closeWALRotationIntentTempAfterFailureV1(fmt.Errorf("sync WAL rotation intent: %w", err), temp.Close) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close WAL rotation intent temp file: %w", err) }
	currentInfo, err = os.Lstat(tempPath)
	if err != nil {
		return fmt.Errorf("verify WAL rotation intent temp ownership before publication: %w", err)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(openedInfo, currentInfo) {
		return fmt.Errorf("WAL rotation intent temp file identity changed before publication")
	}
	if err := ops.rename(tempPath, path); err != nil { return fmt.Errorf("publish WAL rotation intent: %w", err) }
	renamed = true
	dir, err := ops.openDir(directory)
	if err != nil { return fmt.Errorf("%w: open WAL rotation intent directory: %w", ErrResourceRecoveryTaskConsumerWALRotationIntentDurabilityUncertainV1, err) }
	syncErr := directorySyncError(dir.Sync())
	closeErr := dir.Close()
	if isDirectorySyncUnsupported(syncErr) { syncErr = nil }
	if syncErr != nil { syncErr = fmt.Errorf("sync WAL rotation intent directory: %w", syncErr) }
	if closeErr != nil { closeErr = fmt.Errorf("close WAL rotation intent directory: %w", closeErr) }
	if err := errors.Join(syncErr, closeErr); err != nil { return fmt.Errorf("%w: %w", ErrResourceRecoveryTaskConsumerWALRotationIntentDurabilityUncertainV1, err) }
	return nil
}


// ClearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1 removes
// a prior intent only when the authoritative manifest proves that exact
// rotation was committed. It must be called while holding .wal-rotation.lock.
func ClearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx context.Context, directory string, store *FileResourceRecoveryTaskConsumerWALManifestStoreV1) error {
	return clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(ctx, directory, store, defaultWALRotationIntentFileOpsV1())
}

// The injected operations keep the unlink/directory-sync durability boundary
// testable without changing the public storage contract.
func clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	ops walRotationIntentFileOpsV1,
) error {
	if ctx == nil { return fmt.Errorf("nil WAL rotation intent context") }
	if err := ctx.Err(); err != nil { return err }
	if store == nil { return fmt.Errorf("nil WAL manifest store") }
	loadIntent := ops.loadIntent
	if loadIntent == nil {
		loadIntent = LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1
	}
	intent, err := loadIntent(ctx, directory)
	if errors.Is(err, os.ErrNotExist) { return nil }
	if err != nil { return err }
	if intent.Phase != ResourceRecoveryTaskConsumerWALRotationCommittedV1 { return fmt.Errorf("cannot clear an uncommitted WAL rotation intent") }
	loadManifest := ops.loadManifest
	if loadManifest == nil {
		loadManifest = func(ctx context.Context, store *FileResourceRecoveryTaskConsumerWALManifestStoreV1) (ResourceRecoveryTaskConsumerWALManifestV1, error) {
			return store.Load(ctx)
		}
	}
	manifest, err := loadManifest(ctx, store)
	if err != nil { return err }
	if manifest.Generation != intent.TargetGeneration || manifest.ActiveSegmentID != intent.NextActiveSegmentID ||
		manifest.ActiveFileName != intent.NextActiveFileName || len(manifest.Segments) == 0 ||
		!equalResourceRecoveryTaskConsumerWALSegmentV1(manifest.Segments[len(manifest.Segments)-1], intent.Sealed) {
		return fmt.Errorf("authoritative WAL manifest does not prove the recorded rotation committed")
	}
	if intent.TargetManifestHash != ([32]byte{}) {
		digest, err := WALManifestDigestV1(manifest)
		if err != nil { return fmt.Errorf("digest authoritative WAL manifest before intent cleanup: %w", err) }
		if digest != intent.TargetManifestHash {
			return fmt.Errorf("authoritative WAL manifest digest differs from committed rotation intent; refusing intent cleanup")
		}
	}
	// A token-bearing intent is the last durable source of ownership identity.
	// Persist an independent tombstone before unlinking it so cleanup can be
	// resumed after a crash without guessing which sidecar belongs to whom.
	if intent.ActiveCreationToken != "" {
		if err := prepareWALRotationCleanupForCommittedIntentV1(ctx, directory, intent, manifest); err != nil {
			return fmt.Errorf("prepare durable WAL ownership cleanup before intent retirement: %w", err)
		}
	}
	if err := ctx.Err(); err != nil { return err }
	if ops.remove == nil || ops.openDir == nil { return fmt.Errorf("WAL rotation intent clear file operations are not fully configured") }
	path := filepath.Join(directory, ".wal-rotation.intent.json")
	if err := ops.remove(path); err != nil && !errors.Is(err, os.ErrNotExist) { return fmt.Errorf("remove committed WAL rotation intent: %w", err) }
	// Once unlink succeeds, any later failure means the directory entry's
	// crash durability is unknown. Report that distinct state so callers do
	// not mistake an absent path for a durably completed retirement.
	dir, err := ops.openDir(directory)
	if err != nil {
		return fmt.Errorf("%w: open WAL rotation intent directory after unlink: %w", ErrResourceRecoveryTaskConsumerWALRotationIntentClearDurabilityUncertainV1, err)
	}
	syncErr := directorySyncError(dir.Sync())
	closeErr := dir.Close()
	if isDirectorySyncUnsupported(syncErr) { syncErr = nil }
	if syncErr != nil { syncErr = fmt.Errorf("sync WAL rotation intent directory after clear: %w", syncErr) }
	if closeErr != nil { closeErr = fmt.Errorf("close WAL rotation intent directory after clear: %w", closeErr) }
	if err := errors.Join(syncErr, closeErr); err != nil {
		return fmt.Errorf("%w: %w", ErrResourceRecoveryTaskConsumerWALRotationIntentClearDurabilityUncertainV1, err)
	}
	return nil
}

// RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1 serializes
// intent retirement with both rotation and recovery. Unlike the low-level
// Clear helper, this public operation acquires the rotation lock itself.
type walRotationIntentRetirementLifecycleLockOpsV1 struct {
	acquireRetentionFence func(string) (*fileResourceRecoveryTaskConsumerWALLockV1, error)
	acquireReaderGate func(string) (*FileResourceRecoveryTaskConsumerWALReaderGateV1, error)
	acquireRotationLock func(string) (*fileResourceRecoveryTaskConsumerWALLockV1, error)
}

func defaultWALRotationIntentRetirementLifecycleLockOpsV1() walRotationIntentRetirementLifecycleLockOpsV1 {
	return walRotationIntentRetirementLifecycleLockOpsV1{
		acquireRetentionFence: AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1,
		acquireReaderGate: AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1,
		acquireRotationLock: func(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
			return acquireFileResourceRecoveryTaskConsumerWALLockV1(filepath.Join(directory, ".wal-rotation.lock"))
		},
	}
}

func RetireCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
) error {
	return retireCommittedWALRotationIntentWithLifecycleLockOpsV1(
		ctx, directory, store, defaultWALRotationIntentRetirementLifecycleLockOpsV1(),
	)
}

// retireCommittedWALRotationIntentWithLifecycleLockOpsV1 preserves the
// production lock order while allowing tests to isolate platform directory
// durability from the contention/ownership behavior under test.
func retireCommittedWALRotationIntentWithLifecycleLockOpsV1(
	ctx context.Context,
	directory string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	lockOps walRotationIntentRetirementLifecycleLockOpsV1,
) (retErr error) {
	if lockOps.acquireRetentionFence == nil || lockOps.acquireReaderGate == nil || lockOps.acquireRotationLock == nil {
		return fmt.Errorf("incomplete WAL rotation retirement lifecycle lock operations")
	}
	if ctx == nil { return fmt.Errorf("nil WAL rotation retirement context") }
	if err := ctx.Err(); err != nil { return err }
	if store == nil { return fmt.Errorf("nil WAL manifest store") }
	if directory == "" { return fmt.Errorf("empty WAL rotation retirement directory") }
	absolute, err := filepath.Abs(directory)
	if err != nil { return fmt.Errorf("resolve WAL rotation retirement directory: %w", err) }
	if filepath.Clean(absolute) != filepath.Clean(filepath.Dir(store.path)) {
		return fmt.Errorf("WAL rotation retirement directory must match manifest directory")
	}

	// Match the lock order used by Rotation and Recovery:
	// retention fence -> reader gate -> rotation lock.
	retentionFence, err := lockOps.acquireRetentionFence(absolute)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return fmt.Errorf("WAL retention is in progress; intent retirement refused: %w", err) }
		return fmt.Errorf("acquire WAL retention fence for intent retirement: %w", err)
	}
	defer func() {
		if releaseErr := retentionFence.release(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL retention fence after intent retirement: %w", releaseErr))
		}
	}()

	readerGate, err := lockOps.acquireReaderGate(absolute)
	if err != nil { return fmt.Errorf("acquire WAL lifecycle reader gate for intent retirement: %w", err) }
	defer func() {
		if releaseErr := readerGate.Release(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL lifecycle reader gate after intent retirement: %w", releaseErr))
		}
	}()
	readerCount, err := readerGate.ReaderCount()
	if err != nil { return fmt.Errorf("count WAL readers before intent retirement: %w", err) }
	if readerCount > 0 { return fmt.Errorf("%w: %d", ErrResourceRecoveryTaskConsumerWALActiveReadersV1, readerCount) }

	lock, err := lockOps.acquireRotationLock(absolute)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return fmt.Errorf("WAL rotation lock exists; intent retirement refused: %w", err) }
		return fmt.Errorf("acquire durable WAL rotation retirement lock: %w", err)
	}
	defer func() {
		if releaseErr := lock.release(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL rotation retirement lock: %w", releaseErr))
		}
	}()
	if err := ctx.Err(); err != nil { return err }
	return ClearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentV1(ctx, absolute, store)
}
