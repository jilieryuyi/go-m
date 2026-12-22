package runtime

import (
	"bytes"
	"context"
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
	"unicode/utf8"
)

const resourceRecoveryTaskConsumerWALManifestVersionV1 = 1

// Keep manifest decoding bounded even if the file is replaced or grows while read.
const resourceRecoveryTaskConsumerWALManifestMaxBytesV1 int64 = 16 << 20

var (
	ErrResourceRecoveryTaskConsumerWALManifestConflict = errors.New("WAL manifest generation conflict")
	ErrResourceRecoveryTaskConsumerWALManifestLocked = errors.New("WAL manifest is locked")
	ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain = errors.New("WAL manifest installed but directory durability is uncertain")
)

// ResourceRecoveryTaskConsumerWALSegmentV1 describes one immutable, sealed
// segment. FileName is a basename within the manifest directory, never a path.
type ResourceRecoveryTaskConsumerWALSegmentV1 struct {
	ID string `json:"id"`
	FileName string `json:"file_name"`
	FirstSequence uint64 `json:"first_sequence"`
	LastSequence uint64 `json:"last_sequence"`
	FrameCount uint64 `json:"frame_count"`
	ByteSize uint64 `json:"byte_size"`
	SHA256 [32]byte `json:"sha256"`
	SealedAt time.Time `json:"sealed_at"`
}

// ResourceRecoveryTaskConsumerWALManifestV1 is the authoritative inventory
// of sealed WAL segments and the next active segment identity. Manifest writes
// use generation CAS and durable temp-file replacement.
type ResourceRecoveryTaskConsumerWALManifestV1 struct {
	Version int `json:"version"`
	Generation uint64 `json:"generation"`
	Segments []ResourceRecoveryTaskConsumerWALSegmentV1 `json:"segments"`
	ActiveSegmentID string `json:"active_segment_id,omitempty"`
	ActiveFileName string `json:"active_file_name,omitempty"`
	ActiveFirstSequence uint64 `json:"active_first_sequence,omitempty"`
}

func validateWALManifestEncodedSizeV1(data []byte) error {
	if int64(len(data)) > resourceRecoveryTaskConsumerWALManifestMaxBytesV1 {
		return fmt.Errorf("WAL manifest exceeds maximum size")
	}
	return nil
}

func NewResourceRecoveryTaskConsumerWALManifestV1() ResourceRecoveryTaskConsumerWALManifestV1 {
	return ResourceRecoveryTaskConsumerWALManifestV1{Version: resourceRecoveryTaskConsumerWALManifestVersionV1, Segments: []ResourceRecoveryTaskConsumerWALSegmentV1{}}
}

func ValidateResourceRecoveryTaskConsumerWALManifestV1(manifest ResourceRecoveryTaskConsumerWALManifestV1) error {
	if manifest.Version != resourceRecoveryTaskConsumerWALManifestVersionV1 {
		return fmt.Errorf("unsupported WAL manifest version %d", manifest.Version)
	}
	if manifest.Segments == nil { return fmt.Errorf("WAL manifest segments must not be nil") }
	ids, names := make(map[string]struct{}, len(manifest.Segments)), make(map[string]struct{}, len(manifest.Segments))
	var previousLast uint64
	for i, segment := range manifest.Segments {
		if segment.ID == "" || strings.ContainsAny(segment.ID, "/\\\\") || strings.ContainsRune(segment.ID, 0) || segment.ID == "." || segment.ID == ".." {
			return fmt.Errorf("invalid WAL segment ID at index %d", i)
		}
		if segment.FileName == "" || filepath.Base(segment.FileName) != segment.FileName || strings.ContainsAny(segment.FileName, "/\\\\") || strings.ContainsRune(segment.FileName, 0) || segment.FileName == "." || segment.FileName == ".." {
			return fmt.Errorf("invalid WAL segment file name at index %d", i)
		}
		if _, exists := ids[segment.ID]; exists { return fmt.Errorf("duplicate WAL segment ID %q", segment.ID) }
		if _, exists := names[segment.FileName]; exists { return fmt.Errorf("duplicate WAL segment file name %q", segment.FileName) }
		ids[segment.ID], names[segment.FileName] = struct{}{}, struct{}{}
		if segment.FirstSequence == 0 || segment.LastSequence < segment.FirstSequence || segment.FrameCount == 0 || segment.ByteSize == 0 || segment.ByteSize >= uint64(^uint64(0)>>1) {
			return fmt.Errorf("invalid WAL segment range or size for %q", segment.ID)
		}
		// WAL sequence numbers are contiguous within a segment. Validate the
		// declared count against the inclusive range without overflowing.
		if segment.LastSequence-segment.FirstSequence == ^uint64(0) || segment.FrameCount != segment.LastSequence-segment.FirstSequence+1 {
			return fmt.Errorf("WAL segment %q frame count does not match its sequence range", segment.ID)
		}
		if i > 0 {
			if previousLast == ^uint64(0) || segment.FirstSequence != previousLast+1 {
				return fmt.Errorf("WAL segment %q does not continue the previous sealed sequence range", segment.ID)
			}
		}
		if segment.SHA256 == ([32]byte{}) || segment.SealedAt.IsZero() {
			return fmt.Errorf("WAL segment %q lacks seal digest or timestamp", segment.ID)
		}
		previousLast = segment.LastSequence
	}
	if manifest.ActiveSegmentID == "" {
		if manifest.ActiveFirstSequence != 0 || manifest.ActiveFileName != "" { return fmt.Errorf("active WAL filename and first sequence require an active segment ID") }
	} else {
		if strings.ContainsAny(manifest.ActiveSegmentID, "/\\\\") || strings.ContainsRune(manifest.ActiveSegmentID, 0) || manifest.ActiveSegmentID == "." || manifest.ActiveSegmentID == ".." {
			return fmt.Errorf("invalid active WAL segment ID")
		}
		if _, exists := ids[manifest.ActiveSegmentID]; exists { return fmt.Errorf("active WAL segment ID is already sealed") }
		if manifest.ActiveFirstSequence == 0 { return fmt.Errorf("active WAL segment first sequence must be non-zero") }
		if manifest.ActiveFileName == "" || filepath.Base(manifest.ActiveFileName) != manifest.ActiveFileName || strings.ContainsAny(manifest.ActiveFileName, "/\\\\") || strings.ContainsRune(manifest.ActiveFileName, 0) || manifest.ActiveFileName == "." || manifest.ActiveFileName == ".." {
			return fmt.Errorf("invalid active WAL segment filename")
		}
		if _, exists := names[manifest.ActiveFileName]; exists { return fmt.Errorf("active WAL filename is already sealed") }
		if len(manifest.Segments) > 0 {
			if previousLast == ^uint64(0) || manifest.ActiveFirstSequence != previousLast+1 {
				return fmt.Errorf("active WAL segment does not continue sealed history")
			}
		}
	}
	return nil
}

type resourceRecoveryTaskConsumerWALManifestTempFileV1 interface {
	Name() string
	Stat() (os.FileInfo, error)
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type resourceRecoveryTaskConsumerWALManifestDirectoryV1 interface {
	Sync() error
	Close() error
}

type FileResourceRecoveryTaskConsumerWALManifestStoreV1 struct {
	mu sync.Mutex
	path string
	persist func(ResourceRecoveryTaskConsumerWALManifestV1) error
	syncDirectory func(string) error
	lockDirectorySync func(string) error
	openDirectory func(string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error)
	createTemp func(string, string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error)
	renameFile func(string, string) error
	removeFile func(string) error
	removeLock func(string) error
	openManifestFile func(string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error)
	// loadForReconciliation is an optional state-machine test seam. Production stores leave it nil and use the locked Load path.
	loadForReconciliation func(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error)
	// sameFile permits deterministic identity-race tests on filesystems whose
	// FileInfo identity snapshots are unstable across rename operations.
	// Production stores leave it nil and use os.SameFile.
	sameFile func(os.FileInfo, os.FileInfo) bool
	// pendingDurability records that this instance completed a rename but its
	// directory flush failed. A later locked directory sync of the current
	// manifest (possibly installed by another store instance) resolves it.
	pendingDurability bool
}

func finishWALManifestInitializationV1(
	lock func() error,
	result **FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	retErr *error,
) {
	if lock == nil {
		return
	}
	if releaseErr := lock(); releaseErr != nil {
		*retErr = errors.Join(*retErr, fmt.Errorf("release WAL manifest lock after initialization: %w", releaseErr))
		*result = nil
	}
}

func OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(path string) (result *FileResourceRecoveryTaskConsumerWALManifestStoreV1, retErr error) {
	if path == "" { return nil, fmt.Errorf("WAL manifest path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve WAL manifest path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { return nil, fmt.Errorf("create WAL manifest directory: %w", err) }
	store := &FileResourceRecoveryTaskConsumerWALManifestStoreV1{path:absolute}
	store.persist = store.writeAtomic
	store.syncDirectory = store.syncDirectoryDurably
	store.lockDirectorySync = syncResourceRecoveryTaskConsumerWALDirectoryV1
	store.openDirectory = func(dir string) (resourceRecoveryTaskConsumerWALManifestDirectoryV1, error) { return os.Open(dir) }
	store.createTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALManifestTempFileV1, error) { return os.CreateTemp(dir, pattern) }
	store.renameFile = os.Rename
	store.removeFile = os.Remove
	store.removeLock = os.Remove
	store.openManifestFile = func(path string) (resourceRecoveryTaskConsumerWALManifestReaderV1, error) { return os.Open(path) }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lock, err := store.acquireLock(ctx)
	if err != nil { return nil, err }
	defer finishWALManifestInitializationV1(lock, &result, &retErr)
	if _, err := os.Stat(absolute); errors.Is(err, os.ErrNotExist) {
		if err := store.writeAtomic(NewResourceRecoveryTaskConsumerWALManifestV1()); err != nil { return nil, fmt.Errorf("initialize WAL manifest: %w", err) }
	} else if err != nil { return nil, fmt.Errorf("stat WAL manifest: %w", err) }
	if _, err := store.loadUnlocked(); err != nil { return nil, err }
	return store, nil
}

func wrapWALManifestLockCloseErrorV1(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("close owned WAL manifest lock directory: %w", err)
}

func releaseWALManifestLockV1(
	lockPath string,
	ownedInfo os.FileInfo,
	closeOwned func() error,
	removeLock func(string) error,
) error {
	return releaseWALManifestLockWithOpsV1(lockPath, ownedInfo, os.Lstat, closeOwned, removeLock)
}

// releaseWALManifestLockWithOpsV1 keeps filesystem identity observations
// injectable so replacement races can be tested deterministically on platforms
// whose directory FileInfo identity semantics differ.
func releaseWALManifestLockWithOpsV1(
	lockPath string,
	ownedInfo os.FileInfo,
	lstat func(string) (os.FileInfo, error),
	closeOwned func() error,
	removeLock func(string) error,
) (retErr error) {
	closed := false
	closeHandle := func() error {
		if closed {
			return nil
		}
		closed = true
		return wrapWALManifestLockCloseErrorV1(closeOwned())
	}
	defer func() {
		retErr = errors.Join(retErr, closeHandle())
	}()

	if lstat == nil {
		return fmt.Errorf("WAL manifest lock identity stat operation is not configured")
	}
	currentInfo, err := lstat(lockPath)
	if err != nil {
		return fmt.Errorf("inspect WAL manifest lock before release: %w", err)
	}
	if !currentInfo.IsDir() || currentInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(ownedInfo, currentInfo) {
		return fmt.Errorf("refuse to release WAL manifest lock: directory ownership changed")
	}
	// Close the owned directory handle before removing the lock directory.
	// This is required on platforms that reject removing an open directory.
	// Even when Close fails, revalidate the pathname so a concurrent
	// replacement refusal is not hidden by the close error.
	closeErr := closeHandle()
	// Close is an external filesystem boundary: revalidate ownership before
	// unlinking so a replacement installed during Close is never removed.
	currentInfo, err = lstat(lockPath)
	if err != nil {
		return errors.Join(fmt.Errorf("revalidate WAL manifest lock after close: %w", err), closeErr)
	}
	if !currentInfo.IsDir() || currentInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(ownedInfo, currentInfo) {
		return errors.Join(fmt.Errorf("refuse to release WAL manifest lock: directory ownership changed after close"), closeErr)
	}
	// A failed close means the owned handle may still be live. Never remove
	// the directory in that case, even when its pathname still matches.
	if closeErr != nil {
		return closeErr
	}
	if removeLock == nil {
		return fmt.Errorf("WAL manifest lock removal operation is not configured")
	}
	if err := removeLock(lockPath); err != nil {
		return fmt.Errorf("release WAL manifest lock: %w", err)
	}
	return nil
}

func removeOwnedWALManifestLockDirectoryV1(lockPath string, ownedInfo os.FileInfo, removeLock func(string) error) error {
	currentInfo, err := os.Lstat(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspect WAL manifest lock before failed-acquisition cleanup: %w", err)
	}
	if !os.SameFile(ownedInfo, currentInfo) {
		return fmt.Errorf("refuse to clean up replaced WAL manifest lock directory")
	}
	if removeLock == nil {
		return fmt.Errorf("WAL manifest lock removal operation is not configured")
	}
	if err := removeLock(lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clean up owned WAL manifest lock directory: %w", err)
	}
	return nil
}

func (s *FileResourceRecoveryTaskConsumerWALManifestStoreV1) acquireLock(ctx context.Context) (func() error, error) {
	lockPath := s.path + ".lock"
	for {
		err := os.Mkdir(lockPath, 0700)
		if err == nil {
			createdInfo, lstatErr := os.Lstat(lockPath)
			if lstatErr != nil {
				return nil, fmt.Errorf("identify newly created WAL manifest lock directory: %w", lstatErr)
			}
			ownedDir, openErr := os.Open(lockPath)
			if openErr != nil {
				cleanupErr := removeOwnedWALManifestLockDirectoryV1(lockPath, createdInfo, s.removeLock)
				return nil, errors.Join(fmt.Errorf("open owned WAL manifest lock directory: %w", openErr), cleanupErr)
			}
			ownedInfo, statErr := ownedDir.Stat()
			if statErr != nil {
				closeErr := ownedDir.Close()
				cleanupErr := removeOwnedWALManifestLockDirectoryV1(lockPath, createdInfo, s.removeLock)
				return nil, errors.Join(
					fmt.Errorf("inspect owned WAL manifest lock directory: %w", statErr),
					wrapWALManifestLockCloseErrorV1(closeErr),
					cleanupErr,
				)
			}
			if !os.SameFile(createdInfo, ownedInfo) {
				closeErr := ownedDir.Close()
				cleanupErr := removeOwnedWALManifestLockDirectoryV1(lockPath, createdInfo, s.removeLock)
				return nil, errors.Join(
					fmt.Errorf("WAL manifest lock directory changed identity while opening"),
					wrapWALManifestLockCloseErrorV1(closeErr),
					cleanupErr,
				)
			}
			if s.lockDirectorySync == nil {
				closeErr := ownedDir.Close()
				cleanupErr := removeOwnedWALManifestLockDirectoryV1(lockPath, ownedInfo, s.removeLock)
				return nil, errors.Join(fmt.Errorf("WAL manifest lock directory sync operation is not configured"), wrapWALManifestLockCloseErrorV1(closeErr), cleanupErr)
			}
			if syncErr := s.lockDirectorySync(filepath.Dir(lockPath)); syncErr != nil {
				closeErr := ownedDir.Close()
				cleanupErr := removeOwnedWALManifestLockDirectoryV1(lockPath, ownedInfo, s.removeLock)
				cleanupSyncErr := s.lockDirectorySync(filepath.Dir(lockPath))
				return nil, errors.Join(fmt.Errorf("persist WAL manifest lock directory: %w", syncErr), wrapWALManifestLockCloseErrorV1(closeErr), cleanupErr, cleanupSyncErr)
			}
			return func() error {
				removeAndSync := func(path string) error {
					if err := s.removeLock(path); err != nil { return err }
					if s.lockDirectorySync == nil { return fmt.Errorf("WAL manifest lock directory sync operation is not configured") }
					return s.lockDirectorySync(filepath.Dir(path))
				}
				return releaseWALManifestLockV1(lockPath, ownedInfo, ownedDir.Close, removeAndSync)
			}, nil
		}
		// Inspect the pathname after every failed Mkdir, before classifying
		// the platform-specific error. Windows may report an existing regular
		// file with a different errno than EEXIST; it must still fail promptly
		// rather than being mistaken for a contended directory until timeout.
		currentInfo, statErr := os.Lstat(lockPath)
		if statErr == nil {
			if !currentInfo.IsDir() || currentInfo.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("acquire WAL manifest lock: existing lock path %s is not a real directory", lockPath)
			}
			if !errors.Is(err, os.ErrExist) && !isLockDirectoryContention(err) {
				return nil, fmt.Errorf("acquire WAL manifest lock: %w", err)
			}
		} else {
			if !errors.Is(statErr, os.ErrNotExist) {
				return nil, fmt.Errorf("inspect contended WAL manifest lock path %s: %w", lockPath, statErr)
			}
			if !errors.Is(err, os.ErrExist) && !isLockDirectoryContention(err) {
				return nil, fmt.Errorf("acquire WAL manifest lock: %w", err)
			}
		}
		select {
		case <-ctx.Done(): return nil, fmt.Errorf("%w at %s: %w", ErrResourceRecoveryTaskConsumerWALManifestLocked, lockPath, ctx.Err())
		case <-time.After(10*time.Millisecond):
		}
	}
}

type resourceRecoveryTaskConsumerWALManifestReaderV1 interface {
	io.Reader
	Stat() (os.FileInfo, error)
	Chmod(os.FileMode) error
	Close() error
}

func readWALManifestFileV1(file resourceRecoveryTaskConsumerWALManifestReaderV1) (data []byte, retErr error) {
	if file == nil {
		return nil, fmt.Errorf("WAL manifest file handle is nil")
	}
	defer func() {
		if err := file.Close(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close WAL manifest after read: %w", err))
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat opened WAL manifest: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("WAL manifest is not a regular file")
	}
	if info.Size() > resourceRecoveryTaskConsumerWALManifestMaxBytesV1 {
		return nil, fmt.Errorf("WAL manifest exceeds maximum size of %d bytes", resourceRecoveryTaskConsumerWALManifestMaxBytesV1)
	}
	if err := file.Chmod(0600); err != nil {
		return nil, fmt.Errorf("secure opened WAL manifest: %w", err)
	}
	// The Stat size check is only an early rejection: the opened file may grow
	// after Stat, so cap the actual read and consume at most one detection byte.
	data, err = io.ReadAll(io.LimitReader(file, resourceRecoveryTaskConsumerWALManifestMaxBytesV1+1))
	if err != nil {
		return nil, fmt.Errorf("read opened WAL manifest: %w", err)
	}
	if int64(len(data)) > resourceRecoveryTaskConsumerWALManifestMaxBytesV1 {
		return nil, fmt.Errorf("WAL manifest exceeds maximum size of %d bytes", resourceRecoveryTaskConsumerWALManifestMaxBytesV1)
	}
	return data, nil
}

func (s *FileResourceRecoveryTaskConsumerWALManifestStoreV1) loadUnlocked() (ResourceRecoveryTaskConsumerWALManifestV1, error) {
	before, err := os.Lstat(s.path)
	if err != nil {
		return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("inspect WAL manifest path: %w", err)
	}
	if !before.Mode().IsRegular() {
		return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("WAL manifest path is not a regular file")
	}
	if s.openManifestFile == nil {
		return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("WAL manifest open operation is not configured")
	}
	file, err := s.openManifestFile(s.path)
	if err != nil {
		return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("open WAL manifest: %w", err)
	}
	opened, statErr := file.Stat()
	if statErr != nil {
		primaryErr := fmt.Errorf("stat opened WAL manifest: %w", statErr)
		return ResourceRecoveryTaskConsumerWALManifestV1{}, errors.Join(primaryErr, file.Close())
	}
	sameFile := s.sameFile
	if sameFile == nil { sameFile = os.SameFile }
	if !opened.Mode().IsRegular() || !sameFile(before, opened) {
		primaryErr := fmt.Errorf("WAL manifest path changed identity while opening")
		return ResourceRecoveryTaskConsumerWALManifestV1{}, errors.Join(primaryErr, file.Close())
	}
	data, err := readWALManifestFileV1(file)
	if err != nil { return ResourceRecoveryTaskConsumerWALManifestV1{}, err }
	// The pathname can be replaced while the opened descriptor is read. Do
	// not accept bytes from a detached inode as the current authoritative
	// manifest: revalidate the path after the bounded read and close.
	current, pathErr := os.Lstat(s.path)
	if pathErr != nil {
		return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("revalidate WAL manifest path after read: %w", pathErr)
	}
	if !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("WAL manifest path changed identity while reading")
	}
	if err := rejectDuplicateWALManifestJSONKeysV1(data); err != nil {
		return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("validate WAL manifest JSON keys: %w", err)
	}
	var manifest ResourceRecoveryTaskConsumerWALManifestV1
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil { return manifest, fmt.Errorf("decode WAL manifest: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("WAL manifest contains trailing JSON data")
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(manifest); err != nil { return manifest, fmt.Errorf("validate WAL manifest: %w", err) }
	return manifest, nil
}

func (s *FileResourceRecoveryTaskConsumerWALManifestStoreV1) Load(ctx context.Context) (manifest ResourceRecoveryTaskConsumerWALManifestV1, retErr error) {
	if s == nil { return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("nil WAL manifest store") }
	if ctx == nil { return ResourceRecoveryTaskConsumerWALManifestV1{}, fmt.Errorf("nil WAL manifest context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerWALManifestV1{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := s.acquireLock(ctx)
	if err != nil { return ResourceRecoveryTaskConsumerWALManifestV1{}, err }
	defer func() { if releaseErr := lock(); releaseErr != nil { retErr = errors.Join(retErr, releaseErr) } }()
	return s.loadUnlocked()
}

// CompareAndSwap atomically installs next only when the persisted generation
// equals expectedGeneration. Generation increments exactly once per commit.
func (s *FileResourceRecoveryTaskConsumerWALManifestStoreV1) CompareAndSwap(
	ctx context.Context, expectedGeneration uint64, next ResourceRecoveryTaskConsumerWALManifestV1,
) (retErr error) {
	if s == nil { return fmt.Errorf("nil WAL manifest store") }
	if ctx == nil { return fmt.Errorf("nil WAL manifest context") }
	if err := ctx.Err(); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := s.acquireLock(ctx)
	if err != nil { return err }
	defer func() { if releaseErr := lock(); releaseErr != nil { retErr = errors.Join(retErr, releaseErr) } }()
	current, err := s.loadUnlocked()
	if err != nil { return err }
	pendingDurabilityRecovered := false
	if s.pendingDurability {
		// Another store instance may have installed a newer manifest after
		// this instance's rename but before its directory sync could be retried.
		// The process-wide file lock serializes that replacement; syncing the
		// currently installed directory entry establishes durability for the
		// latest manifest and supersedes this instance's stale pending record.
		if s.syncDirectory == nil {
			return fmt.Errorf("%w: directory sync operation is not configured", ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain)
		}
		if syncErr := s.syncDirectory(filepath.Dir(s.path)); syncErr != nil {
			return fmt.Errorf("%w: retry directory sync before next CAS: %w", ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain, syncErr)
		}
		s.pendingDurability = false
		pendingDurabilityRecovered = true
	}
	if expectedGeneration == ^uint64(0) { return fmt.Errorf("WAL manifest generation exhausted") }
	if next.Generation != expectedGeneration+1 { return fmt.Errorf("next WAL manifest generation must be %d", expectedGeneration+1) }
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(next); err != nil { return err }
	if current.Generation != expectedGeneration {
		// A previous attempt on this instance may have renamed next successfully
		// but failed the directory sync. The pending barrier above has now
		// completed; recognize only that exact replay as success, never a
		// merely newer generation or a value installed by another instance.
		if pendingDurabilityRecovered && current.Generation == next.Generation {
			currentData, currentErr := json.Marshal(current)
			nextData, nextErr := json.Marshal(next)
			if currentErr == nil && nextErr == nil && bytes.Equal(currentData, nextData) {
				return nil
			}
		}
		return fmt.Errorf("%w: expected %d, found %d", ErrResourceRecoveryTaskConsumerWALManifestConflict, expectedGeneration, current.Generation)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestTransitionV1(current, next); err != nil { return err }
	if s.persist == nil {
		return fmt.Errorf("WAL manifest persistence operation is not configured")
	}
	return s.persist(next)
}

// ValidateResourceRecoveryTaskConsumerWALManifestTransitionV1 enforces the
// append-only history invariant. Sealed segment metadata is immutable and
// existing entries cannot be removed or reordered by an ordinary manifest CAS.
// Retention must use a separately authorized protocol rather than silently
// rewriting the authoritative inventory.
func ValidateResourceRecoveryTaskConsumerWALManifestTransitionV1(
	current, next ResourceRecoveryTaskConsumerWALManifestV1,
) error {
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(current); err != nil {
		return fmt.Errorf("invalid current WAL manifest: %w", err)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(next); err != nil {
		return fmt.Errorf("invalid next WAL manifest: %w", err)
	}
	if current.Generation == ^uint64(0) || next.Generation != current.Generation+1 {
		return fmt.Errorf("WAL manifest transition must advance exactly one generation")
	}
	if len(next.Segments) < len(current.Segments) {
		return fmt.Errorf("WAL manifest transition cannot remove sealed segments")
	}
	for i, previous := range current.Segments {
		if next.Segments[i] != previous {
			return fmt.Errorf("WAL manifest transition modified or reordered sealed segment %q", previous.ID)
		}
	}
	if current.ActiveSegmentID != "" {
		activeChanged := next.ActiveSegmentID != current.ActiveSegmentID ||
			next.ActiveFileName != current.ActiveFileName ||
			next.ActiveFirstSequence != current.ActiveFirstSequence
		if activeChanged {
			if next.ActiveSegmentID == "" {
				return fmt.Errorf("WAL rotation must publish a replacement active segment")
			}
			if len(next.Segments) != len(current.Segments)+1 {
				return fmt.Errorf("WAL rotation must seal exactly the previous active segment")
			}
			sealed := next.Segments[len(next.Segments)-1]
			if sealed.ID != current.ActiveSegmentID || sealed.FileName != current.ActiveFileName ||
				sealed.FirstSequence != current.ActiveFirstSequence {
				return fmt.Errorf("WAL rotation must preserve the previous active segment identity and first sequence")
			}
			if sealed.LastSequence == ^uint64(0) || next.ActiveFirstSequence != sealed.LastSequence+1 {
				return fmt.Errorf("new active WAL segment must begin immediately after the sealed segment")
			}
		}
	}
	return nil
}

func closeWALManifestTempAfterFailureV1(primary error, closeFile func() error) error {
	if closeFile == nil {
		return primary
	}
	if err := closeFile(); err != nil {
		return errors.Join(primary, fmt.Errorf("close WAL manifest temp file after failure: %w", err))
	}
	return primary
}

func removeOwnedWALManifestTempFileV1(path string, ownedInfo os.FileInfo, renameFile func(string, string) error, removeFile func(string) error) error {
	if path == "" || ownedInfo == nil {
		return fmt.Errorf("WAL manifest temp cleanup requires a path and owned file identity")
	}
	if renameFile == nil || removeFile == nil {
		return fmt.Errorf("WAL manifest temp cleanup operations are not configured")
	}
	currentInfo, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat WAL manifest temp path before cleanup: %w", err)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(ownedInfo, currentInfo) {
		return fmt.Errorf("refusing to remove WAL manifest temp path %q because its file identity changed", path)
	}
	quarantineDir, err := os.MkdirTemp(filepath.Dir(path), ".wal-manifest-temp-quarantine-")
	if err != nil {
		return fmt.Errorf("create WAL manifest temp cleanup quarantine: %w", err)
	}
	quarantinedPath := filepath.Join(quarantineDir, filepath.Base(path))
	if err := renameFile(path, quarantinedPath); err != nil {
		// Retain the private directory: its pathname may have been substituted.
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("quarantine WAL manifest temp file: %w", err)
	}
	movedInfo, err := os.Lstat(quarantinedPath)
	if err != nil {
		return fmt.Errorf("inspect quarantined WAL manifest temp file: %w", err)
	}
	if !movedInfo.Mode().IsRegular() || !os.SameFile(ownedInfo, movedInfo) {
		return fmt.Errorf("WAL manifest temp path was replaced; unexpected file preserved at %s", quarantinedPath)
	}
	if err := removeFile(quarantinedPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove quarantined WAL manifest temp file: %w", err)
	}
	// Keep the empty quarantine directory; pathname-based parent removal
	// would reintroduce a directory-substitution race.
	return nil
}

func (s *FileResourceRecoveryTaskConsumerWALManifestStoreV1) writeAtomic(manifest ResourceRecoveryTaskConsumerWALManifestV1) (retErr error) {
	data, err := json.Marshal(manifest)
	if err != nil { return fmt.Errorf("encode WAL manifest: %w", err) }
	if err := validateWALManifestEncodedSizeV1(data); err != nil { return err }
	dir := filepath.Dir(s.path)
	if s.createTemp == nil || s.renameFile == nil || s.removeFile == nil { return fmt.Errorf("WAL manifest file operations are not fully configured") }
	temp, err := s.createTemp(dir, "."+filepath.Base(s.path)+".manifest-*.tmp")
	if err != nil { return fmt.Errorf("create WAL manifest temp file: %w", err) }
	tempPath := temp.Name()
	if tempPath == "" || filepath.Clean(filepath.Dir(tempPath)) != filepath.Clean(dir) || filepath.Clean(tempPath) == filepath.Clean(s.path) {
		invalidPathErr := fmt.Errorf("temporary WAL manifest path %q is empty, outside the manifest directory, or aliases the destination", tempPath)
		return closeWALManifestTempAfterFailureV1(invalidPathErr, temp.Close)
	}
	openedInfo, statErr := temp.Stat()
	if statErr != nil {
		return closeWALManifestTempAfterFailureV1(fmt.Errorf("stat opened WAL manifest temp file: %w", statErr), temp.Close)
	}
	renamed := false
	defer func() {
		if renamed { return }
		if cleanupErr := removeOwnedWALManifestTempFileV1(tempPath, openedInfo, s.renameFile, s.removeFile); cleanupErr != nil {
			retErr = errors.Join(retErr, cleanupErr)
		}
	}()
	pathInfo, lstatErr := os.Lstat(tempPath)
	if lstatErr != nil {
		return closeWALManifestTempAfterFailureV1(fmt.Errorf("stat WAL manifest temp path: %w", lstatErr), temp.Close)
	}
	if !openedInfo.Mode().IsRegular() || !pathInfo.Mode().IsRegular() || !os.SameFile(openedInfo, pathInfo) {
		return closeWALManifestTempAfterFailureV1(fmt.Errorf("WAL manifest temp path %q does not identify the opened regular file", tempPath), temp.Close)
	}
	if err := temp.Chmod(0600); err != nil { return closeWALManifestTempAfterFailureV1(fmt.Errorf("secure WAL manifest temp file: %w", err), temp.Close) }
	n, writeErr := temp.Write(data)
	if writeErr != nil { return closeWALManifestTempAfterFailureV1(fmt.Errorf("write WAL manifest temp file: %w", writeErr), temp.Close) }
	if n != len(data) { return closeWALManifestTempAfterFailureV1(fmt.Errorf("write WAL manifest temp file: %w", io.ErrShortWrite), temp.Close) }
	if err := temp.Sync(); err != nil { return closeWALManifestTempAfterFailureV1(fmt.Errorf("sync WAL manifest temp file: %w", err), temp.Close) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close WAL manifest temp file: %w", err) }
	// Sync and Close are external-call boundaries: the temporary pathname may
	// have been replaced after the initial identity check. Never publish a
	// different inode as the authoritative manifest.
	pathInfo, lstatErr = os.Lstat(tempPath)
	if lstatErr != nil {
		return fmt.Errorf("revalidate WAL manifest temp path before publication: %w", lstatErr)
	}
	if !pathInfo.Mode().IsRegular() || !os.SameFile(openedInfo, pathInfo) {
		return fmt.Errorf("WAL manifest temp path %q changed identity before publication", tempPath)
	}
	if err := s.renameFile(tempPath, s.path); err != nil { return fmt.Errorf("replace WAL manifest: %w", err) }
	renamed = true
	// The rename installed data. Record it so this instance alone may retry the
	// durability barrier if the directory flush below fails.
	s.pendingDurability = true
	if s.syncDirectory == nil {
		return fmt.Errorf("%w: directory sync operation is not configured", ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain)
	}
	if err := s.syncDirectory(dir); err != nil {
		return fmt.Errorf("%w: %w", ErrResourceRecoveryTaskConsumerWALManifestDurabilityUncertain, err)
	}
	s.pendingDurability = false
	return nil
}

// syncDirectoryDurably persists the rename in the containing directory. It is
// deliberately separate from writeAtomic so tests can inject the post-rename
// failure window without process-global filesystem hooks.
func (s *FileResourceRecoveryTaskConsumerWALManifestStoreV1) syncDirectoryDurably(dir string) error {
	if s.openDirectory == nil { return fmt.Errorf("WAL manifest directory open operation is not configured") }
	directory, err := s.openDirectory(dir)
	if err != nil { return fmt.Errorf("open WAL manifest directory: %w", err) }
	syncErr := directorySyncError(directory.Sync())
	if isDirectorySyncUnsupported(syncErr) {
		syncErr = nil
	}
	closeErr := directory.Close()
	if syncErr != nil { syncErr = fmt.Errorf("sync WAL manifest directory: %w", syncErr) }
	if closeErr != nil { closeErr = fmt.Errorf("close WAL manifest directory: %w", closeErr) }
	return errors.Join(syncErr, closeErr)
}

// ResourceRecoveryTaskConsumerWALSegmentDigestV1 returns the digest and size
// for a sealed segment after callers have stopped all writers to that file.
func digestWALSegmentReaderV1(reader io.Reader, closeFile func() error) ([32]byte, uint64, error) {
	var zero [32]byte
	hash := sha256.New()
	size, readErr := io.Copy(hash, reader)
	closeErr := closeFile()
	if readErr != nil {
		primaryErr := fmt.Errorf("hash WAL segment: %w", readErr)
		return zero, 0, joinWALSegmentReadCloseErrorV1(primaryErr, closeErr)
	}
	if closeErr != nil {
		return zero, 0, fmt.Errorf("close WAL segment after hashing: %w", closeErr)
	}
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	return digest, uint64(size), nil
}

func ResourceRecoveryTaskConsumerWALSegmentDigestV1(path string) ([32]byte, uint64, error) {
	var zero [32]byte
	file, err := os.Open(path)
	if err != nil { return zero, 0, fmt.Errorf("open WAL segment: %w", err) }
	return digestWALSegmentReaderV1(file, file.Close)
}

// VerifyResourceRecoveryTaskConsumerWALSegmentV1 validates file identity,
// exact byte size and SHA-256 before a sealed segment is read for recovery.
// ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1 opens one regular-file
// inode, verifies its identity against the initial directory entry, and checks
// the exact bytes returned to the caller against the sealed size and digest.
func joinWALSegmentReadCloseErrorV1(primaryErr, closeErr error) error {
	if closeErr == nil {
		return primaryErr
	}
	return errors.Join(primaryErr, fmt.Errorf("close WAL segment after read failure: %w", closeErr))
}


// validateWALSegmentPathIdentityAfterReadV1 ensures the sealed segment name
// still identifies the inode whose bytes were read. A pathname replacement
// during the read must not be mistaken for a verified current segment.
func validateWALSegmentPathIdentityAfterReadV1(path string, opened os.FileInfo) error {
	return validateWALSegmentPathIdentityAfterReadWithLstatV1(path, opened, os.Lstat)
}

func validateWALSegmentPathIdentityAfterReadWithLstatV1(
	path string,
	opened os.FileInfo,
	lstat func(string) (os.FileInfo, error),
) error {
	if lstat == nil {
		return fmt.Errorf("WAL segment path identity stat operation is not configured")
	}
	current, err := lstat(path)
	if err != nil {
		return fmt.Errorf("stat segment path after read: %w", err)
	}
	if current == nil || !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		return fmt.Errorf("WAL segment path changed identity while reading")
	}
	return nil
}

func ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(directory string, segment ResourceRecoveryTaskConsumerWALSegmentV1) ([]byte, error) {
	if directory == "" {
		return nil, fmt.Errorf("WAL segment directory must not be empty")
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(ResourceRecoveryTaskConsumerWALManifestV1{
		Version:resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments:[]ResourceRecoveryTaskConsumerWALSegmentV1{segment},
	}); err != nil { return nil, err }
	path := filepath.Join(directory, segment.FileName)
	before, err := os.Lstat(path)
	if err != nil { return nil, fmt.Errorf("stat WAL segment %q: %w", segment.ID, err) }
	if !before.Mode().IsRegular() { return nil, fmt.Errorf("WAL segment %q is not a regular file", segment.ID) }
	file, err := os.Open(path)
	if err != nil { return nil, fmt.Errorf("open WAL segment %q: %w", segment.ID, err) }
	opened, statErr := file.Stat()
	if statErr != nil {
		primaryErr := fmt.Errorf("stat opened WAL segment %q: %w", segment.ID, statErr)
		return nil, joinWALSegmentReadCloseErrorV1(primaryErr, file.Close())
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		primaryErr := fmt.Errorf("WAL segment %q changed identity while opening", segment.ID)
		return nil, joinWALSegmentReadCloseErrorV1(primaryErr, file.Close())
	}
	// Bound reads by the manifest's declared size plus one byte. The extra
	// byte detects concurrent growth or a forged size without allowing an
	// unexpectedly large segment to drive an unbounded ReadAll allocation.
	data, readErr := io.ReadAll(io.LimitReader(file, int64(segment.ByteSize)+1))
	closeErr := file.Close()
	if readErr != nil {
		return nil, joinWALSegmentReadCloseErrorV1(fmt.Errorf("read WAL segment %q: %w", segment.ID, readErr), closeErr)
	}
	if closeErr != nil { return nil, fmt.Errorf("close WAL segment %q: %w", segment.ID, closeErr) }
	if err := validateWALSegmentPathIdentityAfterReadV1(path, opened); err != nil {
		return nil, fmt.Errorf("revalidate WAL segment %q path after read: %w", segment.ID, err)
	}
	if uint64(len(data)) != segment.ByteSize || sha256.Sum256(data) != segment.SHA256 {
		return nil, fmt.Errorf("WAL segment %q digest or size mismatch", segment.ID)
	}
	return data, nil
}

func VerifyResourceRecoveryTaskConsumerWALSegmentV1(directory string, segment ResourceRecoveryTaskConsumerWALSegmentV1) error {
	_, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentWithLeaseV1(directory, segment)
	return err
}

// VerifyResourceRecoveryTaskConsumerWALSegmentWhileFencedV1 is the same
// verification for callers that already hold the reader gate or a reader
// lease. The gate is an exclusive O_EXCL lock file, so re-acquiring it from
// inside an already-fenced region would fail against the caller's own lock.
func VerifyResourceRecoveryTaskConsumerWALSegmentWhileFencedV1(directory string, segment ResourceRecoveryTaskConsumerWALSegmentV1) error {
	_, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(directory, segment)
	return err
}

// EqualWALManifestBytes reports whether two serialized manifests are byte
// identical; useful for diagnostics and deterministic persistence tests.
func EqualWALManifestBytes(a, b ResourceRecoveryTaskConsumerWALManifestV1) bool {
	left, leftErr := json.Marshal(a); right, rightErr := json.Marshal(b)
	return leftErr == nil && rightErr == nil && bytes.Equal(left, right)
}

// WALSegmentDigestHex is a stable human-readable representation for logs.
func WALSegmentDigestHex(segment ResourceRecoveryTaskConsumerWALSegmentV1) string {
	return hex.EncodeToString(segment.SHA256[:])
}

 
// WALManifestDigestV1 returns the SHA-256 digest of the canonical JSON
// representation used by the durable manifest store. Struct field order and
// encoding/json's deterministic map handling make this stable for this schema.
func WALManifestDigestV1(manifest ResourceRecoveryTaskConsumerWALManifestV1) ([32]byte, error) {
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(manifest); err != nil {
		return [32]byte{}, fmt.Errorf("validate WAL manifest for digest: %w", err)
	}
	data, err := json.Marshal(manifest)
	if err != nil { return [32]byte{}, fmt.Errorf("encode WAL manifest for digest: %w", err) }
	return sha256.Sum256(data), nil
}


// rejectDuplicateWALManifestJSONKeysV1 rejects ambiguous JSON object members
// before a Manifest is decoded and hashed as canonical recovery evidence.
func rejectDuplicateWALManifestJSONKeysV1(data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("WAL manifest JSON is not valid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := consumeWALManifestJSONValueV1(decoder, data); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing JSON data")
		}
		return fmt.Errorf("invalid trailing JSON: %w", err)
	}
	return nil
}

func consumeWALManifestJSONValueV1(decoder *json.Decoder, data []byte) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyStart := decoder.InputOffset()
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return fmt.Errorf("manifest JSON object key is not a string")
			}
			// A key spelled with JSON escapes decodes to the same string as its
			// plain form, so it can alias another member. Only the canonical
			// spelling emitted by the encoder is accepted as recovery evidence.
			// InputOffset points just past the previous member, so the slice
			// still carries the separating comma.
			raw := bytes.TrimSpace(data[keyStart:decoder.InputOffset()])
			raw = bytes.TrimSpace(bytes.TrimPrefix(raw, []byte(",")))
			if !bytes.Equal(raw, canonicalWALManifestJSONKeyV1(key)) {
				return fmt.Errorf("duplicate object key %q: key spelling %s is not canonical", key, raw)
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate object key %q", key)
			}
			seen[key] = struct{}{}
			if err := consumeWALManifestJSONValueV1(decoder, data); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim('}') {
			return fmt.Errorf("unterminated manifest JSON object")
		}
	case '[':
		for decoder.More() {
			if err := consumeWALManifestJSONValueV1(decoder, data); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return fmt.Errorf("unterminated manifest JSON array")
		}
	default:
		return fmt.Errorf("unexpected manifest JSON delimiter %q", delim)
	}
	return nil
}

func canonicalWALManifestJSONKeyV1(key string) []byte {
	var buf bytes.Buffer
	// Match json.Marshal's default encoder, which is what produced the file.
	if err := json.NewEncoder(&buf).Encode(key); err != nil {
		return nil
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}
