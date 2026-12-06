package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// fileResourceRecoveryTaskConsumerWALLockV1 is a durable O_EXCL coordination
// lock. The open descriptor pins the inode for ownership checks until release.
type fileResourceRecoveryTaskConsumerWALLockV1 struct {
	path string
	file *os.File
	info os.FileInfo
}

func acquireFileResourceRecoveryTaskConsumerWALLockV1(path string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
	if path == "" { return nil, fmt.Errorf("WAL coordination lock path must not be empty") }
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil { return nil, err }
	lock := &fileResourceRecoveryTaskConsumerWALLockV1{path:path, file:file}
	fail := func(cause error) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
		owned, statErr := file.Stat()
		closeErr := file.Close()
		var removeErr error
		if statErr == nil {
			if current, lstatErr := os.Lstat(path); lstatErr == nil && os.SameFile(owned, current) {
				removeErr = os.Remove(path)
				if removeErr == nil { removeErr = syncResourceRecoveryTaskConsumerWALDirectoryV1(filepath.Dir(path)) }
			} else if lstatErr != nil && !errors.Is(lstatErr, os.ErrNotExist) { removeErr = lstatErr
			} else if lstatErr == nil { removeErr = ErrResourceRecoveryTaskConsumerWALLockLost }
		} else { removeErr = statErr }
		return nil, errors.Join(cause, closeErr, removeErr)
	}
	if err := file.Chmod(0600); err != nil { return fail(fmt.Errorf("secure WAL coordination lock: %w", err)) }
	if _, err := fmt.Fprintf(file, "pid=%d\n", os.Getpid()); err != nil { return fail(fmt.Errorf("write WAL coordination lock owner: %w", err)) }
	if err := file.Sync(); err != nil { return fail(fmt.Errorf("sync WAL coordination lock: %w", err)) }
	info, err := file.Stat()
	if err != nil { return fail(fmt.Errorf("stat WAL coordination lock: %w", err)) }
	lock.info = info
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(filepath.Dir(path)); err != nil {
		return fail(fmt.Errorf("sync WAL coordination lock directory: %w", err))
	}
	return lock, nil
}

func (l *fileResourceRecoveryTaskConsumerWALLockV1) release() error {
	if l == nil || l.file == nil { return nil }
	current, statErr := os.Lstat(l.path)
	if statErr != nil {
		closeErr := l.file.Close()
		l.file = nil
		if errors.Is(statErr, os.ErrNotExist) {
			return errors.Join(ErrResourceRecoveryTaskConsumerWALLockLost, closeErr)
		}
		return errors.Join(fmt.Errorf("stat WAL coordination lock before release: %w", statErr), closeErr)
	}
	if !os.SameFile(l.info, current) {
		closeErr := l.file.Close()
		l.file = nil
		return errors.Join(ErrResourceRecoveryTaskConsumerWALLockLost, closeErr)
	}
	removeErr := os.Remove(l.path)
	if removeErr == nil { removeErr = syncResourceRecoveryTaskConsumerWALDirectoryV1(filepath.Dir(l.path)) }
	closeErr := l.file.Close()
	l.file = nil
	if removeErr != nil { removeErr = fmt.Errorf("remove and persist WAL coordination lock: %w", removeErr) }
	if closeErr != nil { closeErr = fmt.Errorf("close WAL coordination lock: %w", closeErr) }
	return errors.Join(removeErr, closeErr)
}
