package runtime

import (
	"errors"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

var (
	ErrResourceRecoveryTaskConsumerWALClosed = errors.New("WAL file is closed")
	ErrResourceRecoveryTaskConsumerWALNeedsRecovery = errors.New("WAL file requires reopen and recovery after write failure")
	ErrResourceRecoveryTaskConsumerWALNonMonotonicSequence = errors.New("WAL frame sequence is not strictly increasing")
	ErrResourceRecoveryTaskConsumerWALLocked = errors.New("WAL path is already locked by another writer")
	ErrResourceRecoveryTaskConsumerWALLockLost = errors.New("WAL writer lock ownership was lost")
)

// FileResourceRecoveryTaskConsumerWALV1 is a single-writer append-only WAL.
// Open acquires an exclusive sibling lock file to reject concurrent writers.
type FileResourceRecoveryTaskConsumerWALV1 struct {
	mu sync.Mutex
	path string
	instanceID string
	file *os.File
	lockFile *os.File
	lockPath string
	lastSequence uint64
	closed bool
	lockLost bool
	syncDirectory func(string) error
}

func OpenFileResourceRecoveryTaskConsumerWALV1(path string) (*FileResourceRecoveryTaskConsumerWALV1, error) {
	return OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(path, 0)
}

// OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1 opens one active segment
// whose sequence space continues after previousSequence. Existing frames must
// be strictly later than that boundary.
func OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(
	path string, previousSequence uint64,
) (*FileResourceRecoveryTaskConsumerWALV1, error) {
	if path == "" { return nil, fmt.Errorf("WAL path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve WAL path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
		return nil, fmt.Errorf("create WAL directory: %w", err)
	}
	if resolved, resolveErr := filepath.EvalSymlinks(absolute); resolveErr == nil {
		absolute = resolved
	} else if errors.Is(resolveErr, os.ErrNotExist) {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(absolute))
		if parentErr != nil { return nil, fmt.Errorf("resolve WAL parent directory: %w", parentErr) }
		absolute = filepath.Join(parent, filepath.Base(absolute))
	} else {
		return nil, fmt.Errorf("resolve WAL path symlinks: %w", resolveErr)
	}
	w := &FileResourceRecoveryTaskConsumerWALV1{
		path: absolute, lockPath: absolute + ".lock",
		lastSequence: previousSequence,
		syncDirectory: syncResourceRecoveryTaskConsumerWALDirectoryV1,
	}
	if err := w.acquireWriterLock(); err != nil { return nil, err }
	if err := w.loadOrCreateIdentityLocked(); err != nil {
		_ = w.releaseWriterLock()
		return nil, err
	}
	if err := w.openAndRecoverLocked(); err != nil {
		_ = w.releaseWriterLock()
		return nil, err
	}
	return w, nil
}

// acquireWriterLock uses exclusive lock-file creation as a cross-process
// single-writer guard. A lock left by a crashed process is deliberately not
// reclaimed automatically: guessing that an owner is stale can create two writers.
func (w *FileResourceRecoveryTaskConsumerWALV1) acquireWriterLock() error {
	file, err := os.OpenFile(w.lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) { return fmt.Errorf("%w: %s", ErrResourceRecoveryTaskConsumerWALLocked, w.lockPath) }
		return fmt.Errorf("create WAL writer lock: %w", err)
	}
	w.lockFile = file
	if err := file.Chmod(0600); err != nil {
		cleanupErr := w.cleanupFailedWriterLock(file)
		return errors.Join(fmt.Errorf("secure WAL writer lock: %w", err), cleanupErr)
	}
	if _, err := fmt.Fprintf(file, "pid=%d\n", os.Getpid()); err != nil {
		_ = file.Close(); w.lockFile = nil; _ = os.Remove(w.lockPath)
		return fmt.Errorf("write WAL writer lock owner: %w", err)
	}
	if err := file.Sync(); err != nil {
		cleanupErr := w.cleanupFailedWriterLock(file)
		return errors.Join(fmt.Errorf("sync WAL writer lock: %w", err), cleanupErr)
	}
	syncDirectory := w.syncDirectory
	if syncDirectory == nil { syncDirectory = syncResourceRecoveryTaskConsumerWALDirectoryV1 }
	if err := syncDirectory(filepath.Dir(w.lockPath)); err != nil {
		cleanupErr := w.cleanupFailedWriterLock(file)
		return errors.Join(fmt.Errorf("sync WAL writer lock directory: %w", err), cleanupErr)
	}
	return nil
}

// cleanupFailedWriterLock removes only the lock inode created by this
// acquisition attempt and persists the directory entry removal when possible.
func (w *FileResourceRecoveryTaskConsumerWALV1) cleanupFailedWriterLock(file *os.File) error {
	if file == nil { return nil }
	owned, statErr := file.Stat()
	closeErr := file.Close()
	if w.lockFile == file { w.lockFile = nil }
	var removeErr error
	var syncErr error
	if statErr != nil {
		removeErr = fmt.Errorf("stat failed-acquisition lock: %w", statErr)
	} else if current, err := os.Stat(w.lockPath); err != nil {
		if !errors.Is(err, os.ErrNotExist) { removeErr = fmt.Errorf("stat failed-acquisition lock path: %w", err) }
	} else if !os.SameFile(owned, current) {
		removeErr = ErrResourceRecoveryTaskConsumerWALLockLost
	} else {
		removeErr = os.Remove(w.lockPath)
		if removeErr == nil {
			syncDirectory := w.syncDirectory
			if syncDirectory == nil { syncDirectory = syncResourceRecoveryTaskConsumerWALDirectoryV1 }
			syncErr = syncDirectory(filepath.Dir(w.lockPath))
		}
	}
	if closeErr != nil { closeErr = fmt.Errorf("close failed-acquisition lock: %w", closeErr) }
	if removeErr != nil { removeErr = fmt.Errorf("remove failed-acquisition lock: %w", removeErr) }
	if syncErr != nil { syncErr = fmt.Errorf("sync failed-acquisition lock removal: %w", syncErr) }
	return errors.Join(closeErr, removeErr, syncErr)
}

func (w *FileResourceRecoveryTaskConsumerWALV1) verifyWriterLock() error {
	if w.lockLost || w.lockFile == nil {
		w.lockLost = true
		return ErrResourceRecoveryTaskConsumerWALLockLost
	}
	owned, err := w.lockFile.Stat()
	if err != nil {
		w.lockLost = true
		return fmt.Errorf("%w: stat owned lock: %v", ErrResourceRecoveryTaskConsumerWALLockLost, err)
	}
	current, err := os.Stat(w.lockPath)
	if err != nil {
		w.lockLost = true
		return fmt.Errorf("%w: stat lock path: %v", ErrResourceRecoveryTaskConsumerWALLockLost, err)
	}
	if !os.SameFile(owned, current) {
		w.lockLost = true
		return ErrResourceRecoveryTaskConsumerWALLockLost
	}
	return nil
}

func (w *FileResourceRecoveryTaskConsumerWALV1) releaseWriterLock() error {
	if w.lockFile == nil { return nil }
	owned, statErr := w.lockFile.Stat()
	closeErr := w.lockFile.Close()
	w.lockFile = nil
	var removeErr error
	var syncErr error
	if statErr != nil {
		removeErr = fmt.Errorf("%w: stat owned lock before release: %v", ErrResourceRecoveryTaskConsumerWALLockLost, statErr)
	} else if current, err := os.Stat(w.lockPath); err != nil {
		if errors.Is(err, os.ErrNotExist) { removeErr = ErrResourceRecoveryTaskConsumerWALLockLost
		} else { removeErr = fmt.Errorf("stat WAL writer lock before release: %w", err) }
	} else if !os.SameFile(owned, current) {
		removeErr = ErrResourceRecoveryTaskConsumerWALLockLost
	} else {
		removeErr = os.Remove(w.lockPath)
		if errors.Is(removeErr, os.ErrNotExist) { removeErr = nil }
		if removeErr == nil {
			syncDirectory := w.syncDirectory
			if syncDirectory == nil { syncDirectory = syncResourceRecoveryTaskConsumerWALDirectoryV1 }
			syncErr = syncDirectory(filepath.Dir(w.lockPath))
		}
	}
	if closeErr != nil { closeErr = fmt.Errorf("close WAL writer lock: %w", closeErr) }
	if removeErr != nil { removeErr = fmt.Errorf("remove WAL writer lock: %w", removeErr) }
	if syncErr != nil { syncErr = fmt.Errorf("sync WAL writer lock removal: %w", syncErr) }
	return errors.Join(closeErr, removeErr, syncErr)
}

func (w *FileResourceRecoveryTaskConsumerWALV1) openAndRecoverLocked() error {
	file, err := os.OpenFile(w.path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil { return fmt.Errorf("open WAL file: %w", err) }
	if err := file.Chmod(0600); err != nil { _ = file.Close(); return fmt.Errorf("secure WAL file: %w", err) }
	// Sync on every open, not only when O_EXCL reports creation. If a previous
	// open created the file but its directory sync failed, the next open must
	// retry the durability barrier instead of treating the file as established.
	syncDirectory := w.syncDirectory
	if syncDirectory == nil { syncDirectory = syncResourceRecoveryTaskConsumerWALDirectoryV1 }
	if err := syncDirectory(filepath.Dir(w.path)); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync WAL directory before recovery: %w", err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil { _ = file.Close(); return fmt.Errorf("seek WAL file: %w", err) }
	var offset int64
	last := w.lastSequence
	for {
		frame, err := ReadResourceRecoveryTaskConsumerWALFrameV1(file)
		if errors.Is(err, io.EOF) { break }
		if errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
			if truncateErr := file.Truncate(offset); truncateErr != nil {
				_ = file.Close()
				return fmt.Errorf("truncate incomplete WAL tail: %w", truncateErr)
			}
			if _, seekErr := file.Seek(offset, io.SeekStart); seekErr != nil {
				_ = file.Close()
				return fmt.Errorf("seek recovered WAL tail: %w", seekErr)
			}
			if syncErr := file.Sync(); syncErr != nil { _ = file.Close(); return fmt.Errorf("sync recovered WAL tail: %w", syncErr) }
			break
		}
		if err != nil { _ = file.Close(); return fmt.Errorf("recover WAL at offset %d: %w", offset, err) }
		if frame.Sequence <= last {
			_ = file.Close()
			return fmt.Errorf("%w: got %d after %d", ErrResourceRecoveryTaskConsumerWALNonMonotonicSequence, frame.Sequence, last)
		}
		encoded, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(frame)
		if err != nil { _ = file.Close(); return fmt.Errorf("re-encode recovered WAL frame: %w", err) }
		offset += int64(len(encoded))
		last = frame.Sequence
	}
	if _, err := file.Seek(0, io.SeekEnd); err != nil { _ = file.Close(); return fmt.Errorf("seek WAL append position: %w", err) }
	w.file = file
	w.lastSequence = last
	return nil
}


// loadOrCreateIdentityLocked persists a random file-instance identity beside
// the WAL. The WAL writer lock is already held, so competing openers cannot
// race identity creation.
func (w *FileResourceRecoveryTaskConsumerWALV1) loadOrCreateIdentityLocked() error {
	identityPath := w.path + ".identity"
	info, statErr := os.Lstat(identityPath)
	if statErr == nil {
		if !info.Mode().IsRegular() { return fmt.Errorf("WAL identity sidecar is not a regular file") }
		file, openErr := os.Open(identityPath)
		if openErr != nil { return fmt.Errorf("open WAL identity sidecar: %w", openErr) }
		openedInfo, fileStatErr := file.Stat()
		if fileStatErr != nil || !openedInfo.Mode().IsRegular() || !os.SameFile(info, openedInfo) {
			_ = file.Close()
			if fileStatErr != nil { return fmt.Errorf("stat opened WAL identity sidecar: %w", fileStatErr) }
			return fmt.Errorf("WAL identity sidecar changed while opening")
		}
		if err := file.Chmod(0600); err != nil { _ = file.Close(); return fmt.Errorf("secure WAL identity sidecar: %w", err) }
		data, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if readErr != nil { return fmt.Errorf("read WAL identity sidecar: %w", readErr) }
		if closeErr != nil { return fmt.Errorf("close WAL identity sidecar: %w", closeErr) }
		value := strings.TrimSpace(string(data))
		decoded, decodeErr := hex.DecodeString(value)
		if decodeErr != nil || len(decoded) != 32 || value != strings.ToLower(value) {
			return fmt.Errorf("WAL identity sidecar is malformed")
		}
		w.instanceID = value
		return nil
	}
	if !errors.Is(statErr, os.ErrNotExist) { return fmt.Errorf("stat WAL identity sidecar: %w", statErr) }
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil { return fmt.Errorf("generate WAL instance identity: %w", err) }
	value := hex.EncodeToString(raw[:])
	file, err := os.OpenFile(identityPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil { return fmt.Errorf("create WAL identity sidecar: %w", err) }
	if _, err := file.Write([]byte(value+"\n")); err != nil {
		_ = file.Close()
		_ = os.Remove(identityPath)
		return fmt.Errorf("write WAL identity sidecar: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(identityPath)
		return fmt.Errorf("sync WAL identity sidecar: %w", err)
	}
	if err := file.Close(); err != nil { return fmt.Errorf("close WAL identity sidecar: %w", err) }
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(filepath.Dir(identityPath)); err != nil {
		return fmt.Errorf("sync WAL identity directory: %w", err)
	}
	w.instanceID = value
	return nil
}

// WALIdentity returns the durable random identity stored in the sidecar.
func (w *FileResourceRecoveryTaskConsumerWALV1) WALIdentity() (string, error) {
	if w == nil { return "", ErrResourceRecoveryTaskConsumerWALClosed }
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.instanceID == "" { return "", fmt.Errorf("WAL instance identity is unavailable") }
	return w.instanceID, nil
}

// WALLocation returns the canonical absolute path claimed by this WAL handle.
func (w *FileResourceRecoveryTaskConsumerWALV1) WALLocation() string {
	if w == nil { return "" }
	return w.path
}

// Append writes one frame and syncs it before publishing the sequence in memory.
func (w *FileResourceRecoveryTaskConsumerWALV1) Append(payload []byte) (uint64, error) {
	if w == nil { return 0, ErrResourceRecoveryTaskConsumerWALClosed }
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed { return 0, ErrResourceRecoveryTaskConsumerWALClosed }
	if w.file == nil { return 0, ErrResourceRecoveryTaskConsumerWALNeedsRecovery }
	if err := w.verifyWriterLock(); err != nil { return 0, err }
	if w.lastSequence == ^uint64(0) { return 0, fmt.Errorf("WAL sequence exhausted") }
	sequence := w.lastSequence + 1
	if err := WriteResourceRecoveryTaskConsumerWALFrameV1(w.file, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: sequence, Payload: payload}); err != nil {
		_ = w.file.Close()
		w.file = nil
		return 0, fmt.Errorf("append WAL frame: %w", err)
	}
	if err := w.file.Sync(); err != nil {
		_ = w.file.Close()
		w.file = nil
		return 0, fmt.Errorf("sync WAL frame: %w", err)
	}
	w.lastSequence = sequence
	return sequence, nil
}

func (w *FileResourceRecoveryTaskConsumerWALV1) LastSequence() uint64 {
	if w == nil { return 0 }
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.lastSequence
}

func (w *FileResourceRecoveryTaskConsumerWALV1) Close() error {
	if w == nil { return nil }
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed { return nil }
	w.closed = true
	var fileErr error
	if w.file != nil {
		fileErr = w.file.Close()
		w.file = nil
		if fileErr != nil { fileErr = fmt.Errorf("close WAL file: %w", fileErr) }
	}
	lockErr := w.releaseWriterLock()
	return errors.Join(fileErr, lockErr)
}

// syncResourceRecoveryTaskConsumerWALDirectoryV1 persists a newly created WAL
// directory entry. File.Sync alone does not guarantee that the name survives
// a crash before the containing directory is synchronized.
func syncResourceRecoveryTaskConsumerWALDirectoryV1(path string) error {
	dir, err := os.Open(path)
	if err != nil { return err }
	if err := dir.Sync(); err != nil { _ = dir.Close(); return err }
	if err := dir.Close(); err != nil { return err }
	return nil
}
