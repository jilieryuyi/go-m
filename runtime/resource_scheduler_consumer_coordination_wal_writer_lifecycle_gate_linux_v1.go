//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1 = ".wal-writer-lifecycle.gate"

// acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1 serializes
// lock-path mutations across cooperating writers and recovery actors. The
// persistent gate inode is never unlinked; flock is released by process death.
func acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(directory string) (func() error, error) {
	path := filepath.Join(directory, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)
	fd, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, fmt.Errorf("open WAL writer lifecycle gate: %w", err)
	}
	file := os.NewFile(uintptr(fd), path)
	fail := func(cause error) (func() error, error) {
		return nil, errors.Join(cause, file.Close())
	}
	info, err := file.Stat()
	if err != nil { return fail(fmt.Errorf("stat WAL writer lifecycle gate: %w", err)) }
	if !info.Mode().IsRegular() { return fail(fmt.Errorf("WAL writer lifecycle gate is not a regular file")) }
	if err := file.Chmod(0600); err != nil { return fail(fmt.Errorf("secure WAL writer lifecycle gate: %w", err)) }
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) { break }
	}
	if err != nil { return fail(fmt.Errorf("lock WAL writer lifecycle gate: %w", err)) }
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		if err != nil { return fail(fmt.Errorf("verify WAL writer lifecycle gate path: %w", err)) }
		return fail(fmt.Errorf("WAL writer lifecycle gate path changed while opening"))
	}
	if err := file.Sync(); err != nil {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		return fail(fmt.Errorf("sync WAL writer lifecycle gate: %w", err))
	}
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(directory); err != nil {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		return fail(fmt.Errorf("sync WAL writer lifecycle gate directory: %w", err))
	}
	return func() error {
		unlockErr := syscall.Flock(fd, syscall.LOCK_UN)
		closeErr := file.Close()
		return errors.Join(unlockErr, closeErr)
	}, nil
}
