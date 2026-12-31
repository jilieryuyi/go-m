package runtime

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type fileResourceRecoveryTaskConsumerWALLockFileV1 interface {
	io.Writer
	Chmod(os.FileMode) error
	Sync() error
	Stat() (os.FileInfo, error)
	Close() error
}

// fileResourceRecoveryTaskConsumerWALLockOpsV1 is an instance-scoped seam for
// the filesystem boundaries that determine lock ownership and durability.
// It deliberately avoids package-global hooks so parallel tests are isolated.
type fileResourceRecoveryTaskConsumerWALLockOpsV1 struct {
	openFile       func(string, int, os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error)
	lstat          func(string) (os.FileInfo, error)
	remove         func(string) error
	syncDirectory  func(string) error
	acquireGate    func(string) (func() error, error)
}

func defaultFileResourceRecoveryTaskConsumerWALLockOpsV1() fileResourceRecoveryTaskConsumerWALLockOpsV1 {
	return fileResourceRecoveryTaskConsumerWALLockOpsV1{
		openFile: func(path string, flag int, mode os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) { return os.OpenFile(path, flag, mode) },
		lstat: os.Lstat,
		remove: os.Remove,
		syncDirectory: syncResourceRecoveryTaskConsumerWALDirectoryV1,
		acquireGate: acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1,
	}
}

// fileResourceRecoveryTaskConsumerWALLockV1 is a durable O_EXCL coordination
// lock. The open descriptor pins the inode for ownership checks until release.
type fileResourceRecoveryTaskConsumerWALLockV1 struct {
	path string
	file fileResourceRecoveryTaskConsumerWALLockFileV1
	info os.FileInfo
	ops  fileResourceRecoveryTaskConsumerWALLockOpsV1
}

func acquireFileResourceRecoveryTaskConsumerWALLockV1(path string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
	return acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, defaultFileResourceRecoveryTaskConsumerWALLockOpsV1())
}

func acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path string, ops fileResourceRecoveryTaskConsumerWALLockOpsV1) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
	if path == "" {
		return nil, fmt.Errorf("WAL coordination lock path must not be empty")
	}
	if ops.openFile == nil || ops.lstat == nil || ops.remove == nil || ops.syncDirectory == nil || ops.acquireGate == nil {
		return nil, fmt.Errorf("WAL coordination lock filesystem operations must be complete")
	}
	gateRelease, err := ops.acquireGate(filepath.Dir(path))
	if err != nil { return nil, fmt.Errorf("acquire WAL writer lifecycle gate: %w", err) }
	gateHeld := true
	releaseGate := func() error {
		if !gateHeld { return nil }
		gateHeld = false
		return gateRelease()
	}
	// Fast-path an existing pathname before O_EXCL. On Windows, opening an
	// already-held lock can surface a sharing/permission error instead of
	// os.ErrExist; callers need stable contention classification and must not
	// wait behind the existing owner's handle.
	if _, statErr := ops.lstat(path); statErr == nil {
		return nil, errors.Join(&os.PathError{Op: "open", Path: path, Err: os.ErrExist}, releaseGate())
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, errors.Join(fmt.Errorf("inspect WAL coordination lock path: %w", statErr), releaseGate())
	}
	file, err := ops.openFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		// The pathname can be claimed after the preflight Lstat. Windows may
		// report a sharing/permission error for that O_EXCL race rather than
		// os.ErrExist, so classify the winner by rechecking the path.
		if _, statErr := ops.lstat(path); statErr == nil {
			err = errors.Join(&os.PathError{Op: "open", Path: path, Err: os.ErrExist}, err)
		} else if !errors.Is(statErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("inspect WAL coordination lock after create failure: %w", statErr))
		}
		return nil, errors.Join(err, releaseGate())
	}
	lock := &fileResourceRecoveryTaskConsumerWALLockV1{path: path, file: file, ops: ops}
	fail := func(cause error) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
		owned, statErr := file.Stat()
		closeErr := file.Close()
		var removeErr error
		if statErr == nil {
			if current, lstatErr := ops.lstat(path); lstatErr == nil && os.SameFile(owned, current) {
				removeErr = ops.remove(path)
				if removeErr == nil {
					removeErr = ops.syncDirectory(filepath.Dir(path))
				}
			} else if lstatErr != nil && !errors.Is(lstatErr, os.ErrNotExist) {
				removeErr = lstatErr
			} else if lstatErr == nil {
				removeErr = ErrResourceRecoveryTaskConsumerWALLockLost
			}
		} else {
			removeErr = statErr
		}
		return nil, errors.Join(cause, closeErr, removeErr, releaseGate())
	}
	if err := file.Chmod(0600); err != nil {
		return fail(fmt.Errorf("secure WAL coordination lock: %w", err))
	}
	metadata := fmt.Sprintf("pid=%d\n", os.Getpid())
	identity, identityErr := readResourceRecoveryTaskConsumerWALProcessIdentityV1(os.Getpid())
	if identityErr != nil && !errors.Is(identityErr, errResourceRecoveryTaskConsumerWALProcessIdentityUnsupportedV1) {
		return fail(fmt.Errorf("read WAL coordination lock owner identity: %w", identityErr))
	}
	if identityErr == nil {
		metadata += fmt.Sprintf("process_start_ticks=%d\nprocess_boot_id=%s\n", identity.StartTicks, identity.BootID)
	}
	if _, err := io.WriteString(file, metadata); err != nil {
		return fail(fmt.Errorf("write WAL coordination lock owner: %w", err))
	}
	if err := file.Sync(); err != nil {
		return fail(fmt.Errorf("sync WAL coordination lock: %w", err))
	}
	info, err := file.Stat()
	if err != nil {
		return fail(fmt.Errorf("stat WAL coordination lock: %w", err))
	}
	lock.info = info
	if err := ops.syncDirectory(filepath.Dir(path)); err != nil {
		return fail(fmt.Errorf("sync WAL coordination lock directory: %w", err))
	}
	gateReleaseErr := releaseGate()
	if gateReleaseErr != nil {
		closeErr := file.Close()
		lock.file = nil
		var cleanupErr error
		current, lstatErr := ops.lstat(path)
		switch {
		case errors.Is(lstatErr, os.ErrNotExist):
			// Another cleanup path already removed the owned lock.
		case lstatErr != nil:
			cleanupErr = lstatErr
		case !os.SameFile(info, current):
			cleanupErr = ErrResourceRecoveryTaskConsumerWALLockLost
		default:
			cleanupErr = ops.remove(path)
			if cleanupErr == nil {
				cleanupErr = ops.syncDirectory(filepath.Dir(path))
			}
		}
		return nil, errors.Join(fmt.Errorf("release WAL writer lifecycle gate: %w", gateReleaseErr), closeErr, cleanupErr)
	}
	return lock, nil
}

// verify confirms that the lock path still names the inode pinned by the
// acquired descriptor. It never repairs or removes a path it no longer owns.
func (l *fileResourceRecoveryTaskConsumerWALLockV1) verify() error {
	if l == nil || l.file == nil || l.info == nil {
		return ErrResourceRecoveryTaskConsumerWALLockLost
	}
	current, err := l.ops.lstat(l.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrResourceRecoveryTaskConsumerWALLockLost
		}
		return fmt.Errorf("stat WAL coordination lock: %w", err)
	}
	if !os.SameFile(l.info, current) {
		return ErrResourceRecoveryTaskConsumerWALLockLost
	}
	return nil
}

func (l *fileResourceRecoveryTaskConsumerWALLockV1) release() error {
	if l == nil || l.file == nil { return nil }
	ops := l.ops
	gateRelease, gateErr := ops.acquireGate(filepath.Dir(l.path))
	if gateErr != nil {
		closeErr := l.file.Close()
		l.file = nil
		return errors.Join(fmt.Errorf("acquire WAL writer lifecycle gate before release: %w", gateErr), closeErr)
	}
	current, statErr := ops.lstat(l.path)
	if statErr != nil {
		closeErr := l.file.Close()
		l.file = nil
		return errors.Join(ErrResourceRecoveryTaskConsumerWALLockLost, statErr, closeErr, gateRelease())
	}
	if !os.SameFile(l.info, current) {
		closeErr := l.file.Close()
		l.file = nil
		return errors.Join(ErrResourceRecoveryTaskConsumerWALLockLost, closeErr, gateRelease())
	}
	// Close the descriptor before unlinking: Windows refuses to remove a file
	// that still has an open handle, and the identity check above already
	// proved the path still names this lock.
	var removeErr, closeErr error
	if l.file != nil {
		closeErr = l.file.Close()
		l.file = nil
	}
	if closeErr == nil {
		// Closing the descriptor is an external filesystem boundary. Recheck
		// the pathname afterwards so a replacement installed during Close is
		// never unlinked as though it were the lock inode we owned.
		current, statErr = ops.lstat(l.path)
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			removeErr = ErrResourceRecoveryTaskConsumerWALLockLost
		case statErr != nil:
			removeErr = fmt.Errorf("revalidate WAL coordination lock before unlink: %w", statErr)
		case !os.SameFile(l.info, current):
			removeErr = ErrResourceRecoveryTaskConsumerWALLockLost
		default:
			removeErr = ops.remove(l.path)
			if removeErr == nil { removeErr = ops.syncDirectory(filepath.Dir(l.path)) }
		}
	}
	gateReleaseErr := gateRelease()
	if removeErr != nil { removeErr = fmt.Errorf("remove and persist WAL coordination lock: %w", removeErr) }
	if closeErr != nil { closeErr = fmt.Errorf("close WAL coordination lock: %w", closeErr) }
	return errors.Join(removeErr, closeErr, gateReleaseErr)
}
