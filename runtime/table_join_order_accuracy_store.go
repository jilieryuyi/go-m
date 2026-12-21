package runtime

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// JoinOrderAccuracyStore persists versioned tracker snapshots. Implementations
// must treat snapshots as immutable values and may retain their own copies.
type JoinOrderAccuracyStore interface {
	Load() (JoinOrderAccuracySnapshot, error)
	Save(JoinOrderAccuracySnapshot) error
}

// FileJoinOrderAccuracyStore stores snapshots as JSON using an atomic
// same-directory replacement. It uses only the Go standard library.
type FileJoinOrderAccuracyStore struct {
	Path string
	// LockTimeout bounds waiting for lifecycle and per-operation snapshot locks.
	// Non-positive values use a 30-second default.
	LockTimeout time.Duration
	mu          sync.Mutex
	fileOps     joinAccuracyAtomicFileOps
}

// JoinOrderAccuracyLifecycleLocker optionally serializes the complete lifetime
// of a persistent tracker across processes. Stores without this capability
// retain their existing coordination contract.
type JoinOrderAccuracyLifecycleLocker interface {
	AcquireLifecycleLock() (release func() error, err error)
}

// RecoverStaleJoinOrderAccuracyLock removes a stale lifecycle lock only after
// an operator has independently confirmed that no process can still write the
// associated snapshot. expectedOwner must exactly match the persisted owner
// token; this prevents accidentally recovering a lock that changed since it
// was inspected. The lock directory is first atomically moved aside so a new
// owner can acquire the canonical path without racing cleanup of the old one.
func RecoverStaleJoinOrderAccuracyLock(snapshotPath, expectedOwner string, confirmedNoActiveWriter bool) (retErr error) {
	if snapshotPath == "" {
		return fmt.Errorf("Join accuracy snapshot path is required")
	}
	if expectedOwner == "" {
		return fmt.Errorf("expected Join accuracy lock owner token is required")
	}
	if !confirmedNoActiveWriter {
		return fmt.Errorf("refusing stale Join accuracy lock recovery without explicit no-active-writer confirmation")
	}
	lockPath := snapshotPath + ".lock"
	releaseClaim, err := claimJoinAccuracyRecovery(lockPath)
	if err != nil {
		return err
	}
	defer func() {
		if err := releaseClaim(); err != nil && retErr == nil {
			retErr = err
		}
	}()
	ownerPath := filepath.Join(lockPath, "owner")
	owner, err := readJoinAccuracyLockOwner(ownerPath)
	if err != nil {
		return fmt.Errorf("read stale Join accuracy lock owner: %w", err)
	}
	if string(owner) != expectedOwner {
		return fmt.Errorf("Join accuracy lock owner token changed; refusing recovery")
	}
	var suffix [12]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("generate Join accuracy recovery quarantine name: %w", err)
	}
	quarantine := lockPath + ".recovery-" + hex.EncodeToString(suffix[:])
	if err := os.Rename(lockPath, quarantine); err != nil {
		return fmt.Errorf("quarantine stale Join accuracy lock: %w", err)
	}
	quarantinedOwner, err := readJoinAccuracyLockOwner(filepath.Join(quarantine, "owner"))
	if err != nil || string(quarantinedOwner) != expectedOwner {
		restoreErr := os.Rename(quarantine, lockPath)
		if err != nil {
			err = fmt.Errorf("verify quarantined Join accuracy lock owner: %w", err)
		} else {
			err = fmt.Errorf("quarantined Join accuracy lock owner changed; refusing recovery")
		}
		if restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore quarantined Join accuracy lock: %w", restoreErr))
		}
		return err
	}
	if err := os.RemoveAll(quarantine); err != nil {
		return fmt.Errorf("remove quarantined stale Join accuracy lock %q: %w", quarantine, err)
	}
	return nil
}

// RecoverStaleJoinOrderAccuracyIOLock explicitly recovers the per-operation
// lock left by a crashed FileJoinOrderAccuracyStore Save/Load transaction.
// It has the same operator-confirmation and owner-token requirements as
// RecoverStaleJoinOrderAccuracyLock.
func RecoverStaleJoinOrderAccuracyIOLock(snapshotPath, expectedOwner string, confirmedNoActiveWriter bool) error {
	if snapshotPath == "" {
		return fmt.Errorf("Join accuracy snapshot path is required")
	}
	return RecoverStaleJoinOrderAccuracyLock(snapshotPath+".io", expectedOwner, confirmedNoActiveWriter)
}

// createJoinAccuracyLockOwner creates the owner marker exclusively. Unlike
// os.WriteFile, O_EXCL refuses an already-present path (including a symlink)
// instead of following it and truncating an unrelated target.
func createJoinAccuracyLockOwner(path, token string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := io.Copy(file, strings.NewReader(token))
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		return errors.Join(writeErr, closeErr)
	}
	return nil
}

// AcquireLifecycleLock reserves <snapshot-path>.lock using atomic directory
// creation. The owner token prevents a delayed release from deleting a lock
// directory that was externally replaced after the original lock disappeared.
func (store *FileJoinOrderAccuracyStore) AcquireLifecycleLock() (func() error, error) {
	if store == nil || store.Path == "" {
		return nil, fmt.Errorf("Join accuracy file store requires a path")
	}
	lockPath := store.Path + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0700); err != nil {
		return nil, fmt.Errorf("create Join accuracy lock directory: %w", err)
	}
	timeout := store.LockTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	var tokenBytes [24]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return nil, fmt.Errorf("generate Join accuracy lock owner token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes[:])
	deadline := time.Now().Add(timeout)
	for {
		err := os.Mkdir(lockPath, 0700)
		if err == nil {
			ownerPath := filepath.Join(lockPath, "owner")
			if writeErr := createJoinAccuracyLockOwner(ownerPath, token); writeErr != nil {
				_ = os.Remove(ownerPath)
				_ = os.Remove(lockPath)
				return nil, fmt.Errorf("write Join accuracy lock owner: %w", writeErr)
			}
			var releaseMu sync.Mutex
			released := false
			return func() error {
				releaseMu.Lock()
				defer releaseMu.Unlock()
				if released {
					return nil
				}
				owner, readErr := readJoinAccuracyLockOwner(ownerPath)
				if readErr != nil {
					return fmt.Errorf("read Join accuracy lock owner: %w", readErr)
				}
				if string(owner) != token {
					return fmt.Errorf("Join accuracy lifecycle lock ownership changed")
				}
				if removeErr := os.Remove(ownerPath); removeErr != nil {
					return fmt.Errorf("remove Join accuracy lock owner: %w", removeErr)
				}
				if removeErr := os.Remove(lockPath); removeErr != nil {
					if restoreErr := createJoinAccuracyLockOwner(ownerPath, token); restoreErr != nil {
						return errors.Join(
							fmt.Errorf("remove Join accuracy lifecycle lock: %w", removeErr),
							fmt.Errorf("restore Join accuracy lock owner for retry: %w", restoreErr),
						)
					}
					return fmt.Errorf("remove Join accuracy lifecycle lock: %w", removeErr)
				}
				released = true
				return nil
			}, nil
		}
		if !errors.Is(err, os.ErrExist) && !isLockDirectoryContention(err) {
			return nil, fmt.Errorf("acquire Join accuracy lifecycle lock: %w", err)
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("timed out after %s waiting for Join accuracy lifecycle lock %q", timeout, lockPath)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// acquireSnapshotIOLock serializes each file transaction across all Store
// instances and processes. It is deliberately distinct from the lifecycle
// lock: a persistent tracker may hold the latter for its entire lifetime while
// each Save/Load briefly acquires this operation lock.
func (store *FileJoinOrderAccuracyStore) acquireSnapshotIOLock() (func() error, error) {
	if store == nil || store.Path == "" {
		return nil, fmt.Errorf("Join accuracy file store requires a path")
	}
	lockStore := &FileJoinOrderAccuracyStore{
		Path:        store.Path + ".io",
		LockTimeout: store.LockTimeout,
	}
	return lockStore.AcquireLifecycleLock()
}

// CleanupOrphanedTempFiles removes old, uncommitted atomic-writer temporary
// files. It first acquires the same lifecycle lock used by managed trackers.
// All FileJoinOrderAccuracyStore Save/Load calls coordinate through the
// separate snapshot I/O lock. Callers must still confirm that no external
// writer bypassing the store API is active.
// olderThan must be positive so a currently-created temp file is never
// selected merely because its name matches the atomic-writer pattern.
func (store *FileJoinOrderAccuracyStore) CleanupOrphanedTempFiles(olderThan time.Duration, confirmedNoUnmanagedWriter bool) (removed int, retErr error) {
	if store == nil || store.Path == "" {
		return 0, fmt.Errorf("Join accuracy file store requires a path")
	}
	if olderThan <= 0 {
		return 0, fmt.Errorf("orphan temporary-file age threshold must be positive")
	}
	if !confirmedNoUnmanagedWriter {
		return 0, fmt.Errorf("refusing temporary-file cleanup without confirmation that no unmanaged writer is active")
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		return 0, fmt.Errorf("acquire lifecycle lock for temporary-file cleanup: %w", err)
	}
	defer func() {
		if releaseErr := release(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release lifecycle lock after temporary-file cleanup: %w", releaseErr))
		}
	}()
	releaseIO, err := store.acquireSnapshotIOLock()
	if err != nil {
		return 0, fmt.Errorf("acquire snapshot I/O lock for temporary-file cleanup: %w", err)
	}
	defer func() {
		if releaseErr := releaseIO(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release snapshot I/O lock after temporary-file cleanup: %w", releaseErr))
		}
	}()

	store.mu.Lock()
	defer store.mu.Unlock()

	dir := filepath.Dir(store.Path)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read Join accuracy snapshot directory: %w", err)
	}
	cutoff := time.Now().Add(-olderThan)
	removed = 0
	var cleanupErr error
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, joinAccuracyTempPrefix(store.Path)) || !strings.HasSuffix(name, ".tmp") {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("inspect orphan candidate %q: %w", name, infoErr))
			continue
		}
		if !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
			continue
		}
		path := filepath.Join(dir, name)
		if removeErr := os.Remove(path); removeErr != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("remove orphan temporary file %q: %w", path, removeErr))
			continue
		}
		removed++
	}
	if cleanupErr != nil {
		return removed, cleanupErr
	}
	return removed, nil
}

const maxJoinAccuracySnapshotBytes = 64 << 20

func (store *FileJoinOrderAccuracyStore) Save(snapshot JoinOrderAccuracySnapshot) (retErr error) {
	if store == nil || store.Path == "" {
		return fmt.Errorf("Join accuracy file store requires a path")
	}
	if _, err := RestoreJoinOrderAccuracyTracker(snapshot); err != nil {
		return fmt.Errorf("refusing invalid Join accuracy snapshot: %w", err)
	}
	releaseIO, err := store.acquireSnapshotIOLock()
	if err != nil {
		return fmt.Errorf("acquire Join accuracy snapshot I/O lock for save: %w", err)
	}
	defer func() {
		if releaseErr := releaseIO(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release Join accuracy snapshot I/O lock after save: %w", releaseErr))
		}
	}()
	store.mu.Lock()
	defer store.mu.Unlock()
	dir := filepath.Dir(store.Path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create Join accuracy snapshot directory: %w", err)
	}

	primary, primaryErr := readJoinAccuracySnapshotFile(store.Path)
	previous, previousErr := readJoinAccuracySnapshotFile(store.Path + ".previous")
	if errors.Is(primaryErr, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		return fmt.Errorf("refusing to overwrite a newer Join accuracy snapshot: %w", primaryErr)
	}
	if errors.Is(previousErr, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		return fmt.Errorf("refusing to overwrite a newer previous Join accuracy snapshot: %w", previousErr)
	}
	// Missing slots are normal. A content-corrupt slot may be tolerated only
	// when the other slot is valid, so the known-good generation can be
	// retained. Filesystem/path errors and two unusable slots fail closed.
	if err := validateJoinAccuracySaveSlotErrors(primaryErr, previousErr); err != nil {
		return err
	}
	if primaryErr == nil && previousErr == nil && primary.Generation == previous.Generation {
		primaryBytes, primaryMarshalErr := json.Marshal(primary)
		previousBytes, previousMarshalErr := json.Marshal(previous)
		if primaryMarshalErr != nil || previousMarshalErr != nil {
			return errors.Join(primaryMarshalErr, previousMarshalErr)
		}
		if !bytes.Equal(primaryBytes, previousBytes) {
			return fmt.Errorf("Join accuracy snapshots conflict at generation %d", primary.Generation)
		}
	}
	var highest uint64
	if primaryErr == nil && primary.Generation > highest {
		highest = primary.Generation
	}
	if previousErr == nil && previous.Generation > highest {
		highest = previous.Generation
	}
	if highest == ^uint64(0) {
		return fmt.Errorf("Join accuracy snapshot generation exhausted")
	}
	snapshot.Generation = highest + 1
	snapshot.IntegritySHA256 = ""
	digest, digestErr := joinAccuracySnapshotDigest(snapshot)
	if digestErr != nil {
		return fmt.Errorf("calculate Join accuracy snapshot digest: %w", digestErr)
	}
	snapshot.IntegritySHA256 = digest
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode Join accuracy snapshot: %w", err)
	}
	if len(data) > maxJoinAccuracySnapshotBytes {
		return fmt.Errorf("Join accuracy snapshot exceeds %d bytes", maxJoinAccuracySnapshotBytes)
	}

	// Retain the highest valid generation, regardless of which slot currently
	// contains it. This prevents a stale primary from downgrading a newer backup.
	var retained JoinOrderAccuracySnapshot
	retain := false
	if primaryErr == nil {
		retained = primary
		retain = true
	}
	if previousErr == nil && (!retain || previous.Generation > retained.Generation) {
		retained = previous
		retain = true
	}
	if retain {
		retainedDigest, digestErr := joinAccuracySnapshotDigest(retained)
		if digestErr != nil {
			return fmt.Errorf("calculate retained Join accuracy snapshot digest: %w", digestErr)
		}
		retained.IntegritySHA256 = retainedDigest
		previousData, marshalErr := json.Marshal(retained)
		if marshalErr != nil {
			return fmt.Errorf("encode retained Join accuracy snapshot: %w", marshalErr)
		}
		if err := store.writeSnapshotAtomically(store.Path+".previous", previousData); err != nil {
			return fmt.Errorf("preserve highest Join accuracy snapshot: %w", err)
		}
	}
	if err := store.writeSnapshotAtomically(store.Path, data); err != nil {
		return fmt.Errorf("replace Join accuracy snapshot: %w", err)
	}
	return nil
}

type joinAccuracyAtomicTempFile interface {
	Name() string
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type joinAccuracyAtomicDirectory interface {
	Sync() error
	Close() error
}

type joinAccuracyAtomicFileOps interface {
	CreateTemp(string, string) (joinAccuracyAtomicTempFile, error)
	Rename(string, string) error
	Remove(string) error
	OpenDir(string) (joinAccuracyAtomicDirectory, error)
}

type osJoinAccuracyAtomicFileOps struct{}

func (osJoinAccuracyAtomicFileOps) CreateTemp(dir, pattern string) (joinAccuracyAtomicTempFile, error) {
	return os.CreateTemp(dir, pattern)
}
func (osJoinAccuracyAtomicFileOps) Rename(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}
func (osJoinAccuracyAtomicFileOps) Remove(path string) error { return os.Remove(path) }
func (osJoinAccuracyAtomicFileOps) OpenDir(path string) (joinAccuracyAtomicDirectory, error) {
	return os.Open(path)
}

func (store *FileJoinOrderAccuracyStore) writeSnapshotAtomically(path string, data []byte) error {
	ops := store.fileOps
	if ops == nil {
		ops = osJoinAccuracyAtomicFileOps{}
	}
	return writeJoinAccuracySnapshotAtomicallyWithOps(path, data, ops)
}

func joinAccuracyTempPrefix(snapshotPath string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(snapshotPath)))
	return fmt.Sprintf(".join-accuracy-%x-", sum[:])
}

func joinAccuracyTempPattern(snapshotPath string) string {
	return joinAccuracyTempPrefix(snapshotPath) + "*.tmp"
}

func writeJoinAccuracySnapshotAtomically(path string, data []byte) error {
	return writeJoinAccuracySnapshotAtomicallyWithOps(path, data, osJoinAccuracyAtomicFileOps{})
}

// writeJoinAccuracySnapshotAtomicallyWithOps keeps fault injection scoped to a
// single store instance; production callers always use the OS implementation.
func writeJoinAccuracySnapshotAtomicallyWithOps(path string, data []byte, ops joinAccuracyAtomicFileOps) (retErr error) {
	dir := filepath.Dir(path)
	file, err := ops.CreateTemp(dir, joinAccuracyTempPattern(path))
	if err != nil {
		return fmt.Errorf("create temporary snapshot: %w", err)
	}
	tempPath := file.Name()
	committed := false
	defer func() {
		if committed {
			return
		}
		if removeErr := ops.Remove(tempPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			retErr = errors.Join(retErr, fmt.Errorf("remove temporary snapshot %q: %w", tempPath, removeErr))
		}
	}()
	if err := file.Chmod(0600); err != nil {
		closeErr := file.Close()
		return errors.Join(fmt.Errorf("set snapshot permissions: %w", err), wrapJoinAccuracyCloseError(closeErr))
	}
	if _, err := file.Write(data); err != nil {
		closeErr := file.Close()
		return errors.Join(fmt.Errorf("write snapshot: %w", err), wrapJoinAccuracyCloseError(closeErr))
	}
	if err := file.Sync(); err != nil {
		closeErr := file.Close()
		return errors.Join(fmt.Errorf("sync snapshot: %w", err), wrapJoinAccuracyCloseError(closeErr))
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close snapshot: %w", err)
	}
	if err := ops.Rename(tempPath, path); err != nil {
		return fmt.Errorf("rename snapshot: %w", err)
	}
	committed = true
	// Directory sync is best-effort: some supported filesystems/platforms do
	// not permit syncing directories. Rename has already committed the file.
	if directory, err := ops.OpenDir(dir); err == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}

func wrapJoinAccuracyCloseError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("close temporary snapshot after failure: %w", err)
}

func joinAccuracySnapshotDigest(snapshot JoinOrderAccuracySnapshot) (string, error) {
	snapshot.IntegritySHA256 = ""
	data, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

var errJoinAccuracySnapshotUnsafePath = errors.New("Join accuracy snapshot path is not a regular file or changed during open")

func validateJoinAccuracySaveSlotErrors(primaryErr, previousErr error) error {
	for _, slot := range []struct {
		name string
		err error
		other error
	}{
		{name: "primary", err: primaryErr, other: previousErr},
		{name: "previous", err: previousErr, other: primaryErr},
	} {
		if slot.err == nil || errors.Is(slot.err, os.ErrNotExist) {
			continue
		}
		if errors.Is(slot.err, errJoinAccuracySnapshotUnsafePath) {
			return fmt.Errorf("refusing to replace unsafe %s Join accuracy snapshot slot: %w", slot.name, slot.err)
		}
		var pathErr *os.PathError
		if errors.As(slot.err, &pathErr) {
			return fmt.Errorf("cannot safely inspect %s Join accuracy snapshot slot: %w", slot.name, slot.err)
		}
		if slot.other != nil {
			return fmt.Errorf("refusing to replace Join accuracy snapshots when both slots are unusable (primary: %v; previous: %v)", primaryErr, previousErr)
		}
	}
	return nil
}

func readJoinAccuracySnapshotFile(path string) (JoinOrderAccuracySnapshot, error) {
	// Snapshot slots must be regular files, not symlinks or directories. Check
	// both sides of Open and compare file identity to reject a path swapped
	// between Lstat and Open.
	pathInfo, err := os.Lstat(path)
	if err != nil {
		return JoinOrderAccuracySnapshot{}, err
	}
	if !pathInfo.Mode().IsRegular() {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("%w (mode %s)", errJoinAccuracySnapshotUnsafePath, pathInfo.Mode())
	}
	file, err := os.Open(path)
	if err != nil {
		return JoinOrderAccuracySnapshot{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("stat Join accuracy snapshot: %w", err)
	}
	if !info.Mode().IsRegular() || !os.SameFile(pathInfo, info) {
		return JoinOrderAccuracySnapshot{}, errJoinAccuracySnapshotUnsafePath
	}
	if info.Size() > maxJoinAccuracySnapshotBytes {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy snapshot exceeds %d bytes", maxJoinAccuracySnapshotBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxJoinAccuracySnapshotBytes+1))
	if err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("read Join accuracy snapshot: %w", err)
	}
	if len(data) > maxJoinAccuracySnapshotBytes {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy snapshot exceeds %d bytes", maxJoinAccuracySnapshotBytes)
	}
	// Probe the version before strict field decoding. A future schema may
	// legitimately add fields unknown to this runtime; it must still be
	// classified as unsupported rather than ordinary corruption.
	var versionProbe struct {
		Version int
	}
	if err := json.Unmarshal(data, &versionProbe); err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("decode Join accuracy snapshot header: %w", err)
	}
	if versionProbe.Version > CurrentJoinOrderAccuracySnapshotVersion {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("%w: got %d, current %d", ErrUnsupportedJoinOrderAccuracySnapshotVersion, versionProbe.Version, CurrentJoinOrderAccuracySnapshotVersion)
	}
	var snapshot JoinOrderAccuracySnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("decode Join accuracy snapshot: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy snapshot contains trailing JSON data")
	}
	originalVersion := snapshot.Version
	if originalVersion == 3 {
		if snapshot.IntegritySHA256 == "" {
			return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy snapshot integrity digest is missing")
		}
		expected, digestErr := joinAccuracySnapshotDigest(snapshot)
		if digestErr != nil {
			return JoinOrderAccuracySnapshot{}, fmt.Errorf("calculate Join accuracy snapshot digest: %w", digestErr)
		}
		if !bytes.Equal([]byte(expected), []byte(snapshot.IntegritySHA256)) {
			return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy snapshot integrity digest mismatch")
		}
	} else if originalVersion == 1 || originalVersion == 2 {
		// V1 predates generation metadata; V2 predates integrity metadata.
		if originalVersion == 1 {
			snapshot.Generation = 0
		}
		snapshot.Version = CurrentJoinOrderAccuracySnapshotVersion
		snapshot.IntegritySHA256 = ""
	} else if originalVersion != CurrentJoinOrderAccuracySnapshotVersion {
		if _, err := RestoreJoinOrderAccuracyTracker(snapshot); err != nil {
			return JoinOrderAccuracySnapshot{}, fmt.Errorf("validate Join accuracy snapshot: %w", err)
		}
	}
	if _, err := RestoreJoinOrderAccuracyTracker(snapshot); err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("validate Join accuracy snapshot: %w", err)
	}
	return snapshot, nil
}

// JoinOrderAccuracyLoadReport explains which persisted generation was selected.
type JoinOrderAccuracyLoadReport struct {
	Source            string
	SchemaVersion     int
	Generation        uint64
	IntegrityVerified bool
	UsedPrevious      bool
	RecoveryReason    string
}

// Load returns the highest valid retained generation.
func (store *FileJoinOrderAccuracyStore) Load() (JoinOrderAccuracySnapshot, error) {
	report, err := store.LoadWithReport()
	if err != nil {
		return JoinOrderAccuracySnapshot{}, err
	}
	return report.Snapshot, nil
}

// JoinOrderAccuracyLoadResult contains both the restored snapshot and a
// compact audit record describing the selected file and integrity status.
type JoinOrderAccuracyLoadResult struct {
	Snapshot JoinOrderAccuracySnapshot
	Report   JoinOrderAccuracyLoadReport
}

// LoadWithReport returns the selected snapshot and its recovery provenance.
func validateJoinAccuracyLoadSlotErrors(primaryErr, previousErr error) error {
	for _, slot := range []struct {
		name string
		err error
	}{
		{name: "primary", err: primaryErr},
		{name: "previous", err: previousErr},
	} {
		if slot.err == nil || errors.Is(slot.err, os.ErrNotExist) {
			continue
		}
		if errors.Is(slot.err, errJoinAccuracySnapshotUnsafePath) {
			return fmt.Errorf("refusing to load through unsafe %s Join accuracy snapshot slot: %w", slot.name, slot.err)
		}
		var pathErr *os.PathError
		if errors.As(slot.err, &pathErr) {
			return fmt.Errorf("cannot safely inspect %s Join accuracy snapshot slot: %w", slot.name, slot.err)
		}
	}
	return nil
}

func (store *FileJoinOrderAccuracyStore) LoadWithReport() (result JoinOrderAccuracyLoadResult, retErr error) {
	if store == nil || store.Path == "" {
		return JoinOrderAccuracyLoadResult{}, fmt.Errorf("Join accuracy file store requires a path")
	}
	releaseIO, err := store.acquireSnapshotIOLock()
	if err != nil {
		return JoinOrderAccuracyLoadResult{}, fmt.Errorf("acquire Join accuracy snapshot I/O lock for load: %w", err)
	}
	defer func() {
		if releaseErr := releaseIO(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release Join accuracy snapshot I/O lock after load: %w", releaseErr))
		}
	}()
	store.mu.Lock()
	defer store.mu.Unlock()
	primary, primaryErr := readJoinAccuracySnapshotFile(store.Path)
	previous, previousErr := readJoinAccuracySnapshotFile(store.Path + ".previous")
	if errors.Is(primaryErr, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		return JoinOrderAccuracyLoadResult{}, fmt.Errorf("primary Join accuracy snapshot requires a newer runtime: %w", primaryErr)
	}
	if errors.Is(previousErr, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		return JoinOrderAccuracyLoadResult{}, fmt.Errorf("previous Join accuracy snapshot requires a newer runtime: %w", previousErr)
	}
	if err := validateJoinAccuracyLoadSlotErrors(primaryErr, previousErr); err != nil {
		return JoinOrderAccuracyLoadResult{}, err
	}
	if primaryErr == nil && previousErr == nil {
		if primary.Generation == previous.Generation {
			primaryBytes, primaryMarshalErr := json.Marshal(primary)
			previousBytes, previousMarshalErr := json.Marshal(previous)
			if primaryMarshalErr != nil || previousMarshalErr != nil {
				return JoinOrderAccuracyLoadResult{}, errors.Join(primaryMarshalErr, previousMarshalErr)
			}
			if !bytes.Equal(primaryBytes, previousBytes) {
				return JoinOrderAccuracyLoadResult{}, fmt.Errorf("Join accuracy snapshots conflict at generation %d", primary.Generation)
			}
		}
		if previous.Generation > primary.Generation {
			return JoinOrderAccuracyLoadResult{Snapshot: previous, Report: JoinOrderAccuracyLoadReport{Source: store.Path + ".previous", SchemaVersion: previous.Version, Generation: previous.Generation, IntegrityVerified: previous.IntegritySHA256 != "", UsedPrevious: true, RecoveryReason: "previous-generation-newer"}}, nil
		}
		return JoinOrderAccuracyLoadResult{Snapshot: primary, Report: JoinOrderAccuracyLoadReport{Source: store.Path, SchemaVersion: primary.Version, Generation: primary.Generation, IntegrityVerified: primary.IntegritySHA256 != "", RecoveryReason: "primary-generation-newest"}}, nil
	}
	if primaryErr == nil {
		return JoinOrderAccuracyLoadResult{Snapshot: primary, Report: JoinOrderAccuracyLoadReport{Source: store.Path, SchemaVersion: primary.Version, Generation: primary.Generation, IntegrityVerified: primary.IntegritySHA256 != "", RecoveryReason: "primary-valid-previous-unavailable"}}, nil
	}
	if previousErr == nil {
		return JoinOrderAccuracyLoadResult{Snapshot: previous, Report: JoinOrderAccuracyLoadReport{Source: store.Path + ".previous", SchemaVersion: previous.Version, Generation: previous.Generation, IntegrityVerified: previous.IntegritySHA256 != "", UsedPrevious: true, RecoveryReason: "primary-unavailable-previous-recovered"}}, nil
	}
	if errors.Is(primaryErr, os.ErrNotExist) && errors.Is(previousErr, os.ErrNotExist) {
		return JoinOrderAccuracyLoadResult{}, fmt.Errorf("%w: %s", ErrJoinOrderAccuracySnapshotNotFound, store.Path)
	}
	return JoinOrderAccuracyLoadResult{}, errors.Join(
		fmt.Errorf("primary Join accuracy snapshot unavailable: %w", primaryErr),
		fmt.Errorf("previous Join accuracy snapshot unavailable: %w", previousErr),
	)
}

// SaveJoinOrderAccuracyTracker exports and persists a consistent tracker state.
func SaveJoinOrderAccuracyTracker(store JoinOrderAccuracyStore, tracker *JoinOrderAccuracyTracker) error {
	if store == nil {
		return fmt.Errorf("Join accuracy store is nil")
	}
	snapshot, err := tracker.Export()
	if err != nil {
		return err
	}
	return store.Save(snapshot)
}

// LoadJoinOrderAccuracyTracker loads and validates a persisted tracker state.
func LoadJoinOrderAccuracyTracker(store JoinOrderAccuracyStore) (*JoinOrderAccuracyTracker, error) {
	if store == nil {
		return nil, fmt.Errorf("Join accuracy store is nil")
	}
	snapshot, err := store.Load()
	if err != nil {
		return nil, err
	}
	return RestoreJoinOrderAccuracyTracker(snapshot)
}
