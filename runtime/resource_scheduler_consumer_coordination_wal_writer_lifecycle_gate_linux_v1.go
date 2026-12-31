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
	return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateWithHookV1(directory, nil)
}

// The hook is a deterministic test seam for replacing the directory after its
// initial validation but before the gate is opened.
func acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateWithHookV1(directory string, afterDirectoryStat func() error) (func() error, error) {
	dirInfo, err := os.Lstat(directory)
	if err != nil {
		return nil, fmt.Errorf("stat WAL directory: %w", err)
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("WAL directory is not a real directory")
	}
	if dirInfo.Mode().Perm()&0022 != 0 {
		return nil, fmt.Errorf("WAL directory must not be group- or world-writable")
	}
	dirStat, ok := dirInfo.Sys().(*syscall.Stat_t)
	if !ok || dirStat.Uid != uint32(os.Geteuid()) {
		return nil, fmt.Errorf("WAL directory must be owned by the effective user")
	}
	dirFD, err := syscall.Open(directory, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open pinned WAL directory: %w", err)
	}
	dirFile := os.NewFile(uintptr(dirFD), directory)
	pinnedDir, err := dirFile.Stat()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("stat pinned WAL directory: %w", err), dirFile.Close())
	}
	if !os.SameFile(dirInfo, pinnedDir) {
		return nil, errors.Join(fmt.Errorf("WAL directory changed while pinning"), dirFile.Close())
	}
	if afterDirectoryStat != nil {
		if err := afterDirectoryStat(); err != nil {
			return nil, errors.Join(fmt.Errorf("run WAL directory validation hook: %w", err), dirFile.Close())
		}
	}
	path := filepath.Join(directory, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)
	fd, err := syscall.Openat(dirFD, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1, syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open WAL writer lifecycle gate relative to pinned directory: %w", err), dirFile.Close())
	}
	file := os.NewFile(uintptr(fd), path)
	fail := func(cause error) (func() error, error) {
		return nil, errors.Join(cause, file.Close(), dirFile.Close())
	}
	info, err := file.Stat()
	if err != nil {
		return fail(fmt.Errorf("stat WAL writer lifecycle gate: %w", err))
	}
	if !info.Mode().IsRegular() {
		return fail(fmt.Errorf("WAL writer lifecycle gate is not a regular file"))
	}
	gateStat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || gateStat.Uid != uint32(os.Geteuid()) || gateStat.Nlink != 1 {
		return fail(fmt.Errorf("WAL writer lifecycle gate must be owned by the effective user and have one link"))
	}
	if err := file.Chmod(0600); err != nil {
		return fail(fmt.Errorf("secure WAL writer lifecycle gate: %w", err))
	}
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		return fail(fmt.Errorf("lock WAL writer lifecycle gate: %w", err))
	}
	currentDir, err := os.Lstat(directory)
	if err != nil || !os.SameFile(dirInfo, currentDir) {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		if err != nil {
			return fail(fmt.Errorf("verify WAL directory after acquiring lifecycle gate: %w", err))
		}
		return fail(fmt.Errorf("WAL directory changed while acquiring lifecycle gate"))
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		if err != nil {
			return fail(fmt.Errorf("verify WAL writer lifecycle gate path: %w", err))
		}
		return fail(fmt.Errorf("WAL writer lifecycle gate path changed while opening"))
	}
	if err := file.Sync(); err != nil {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		return fail(fmt.Errorf("sync WAL writer lifecycle gate: %w", err))
	}
	if err := dirFile.Sync(); err != nil {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		return fail(fmt.Errorf("sync pinned WAL writer lifecycle gate directory: %w", err))
	}
	return func() error {
		unlockErr := syscall.Flock(fd, syscall.LOCK_UN)
		closeErr := file.Close()
		dirCloseErr := dirFile.Close()
		return errors.Join(unlockErr, closeErr, dirCloseErr)
	}, nil
}

// acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateWithDirectoryHandleV1
// opens and locks the persistent gate relative to a directory descriptor that
// the caller already pinned. The returned release function owns only the gate
// descriptor; the caller retains ownership of the directory handle.
func acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateWithDirectoryHandleV1(
	directory *resourceRecoveryTaskConsumerWALDirectoryHandleV1,
) (func() error, error) {
	if directory == nil || directory.file == nil {
		return nil, fmt.Errorf("WAL lifecycle gate requires an open pinned directory")
	}
	if err := directory.validatePrivateDirectory(uint32(os.Geteuid())); err != nil {
		return nil, fmt.Errorf("validate pinned WAL lifecycle directory: %w", err)
	}
	dirFD := int(directory.file.Fd())
	fd, err := syscall.Openat(
		dirFD,
		resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1,
		syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,
		0600,
	)
	if err != nil {
		return nil, fmt.Errorf("open WAL lifecycle gate relative to pinned directory: %w", err)
	}
	file := os.NewFile(uintptr(fd), resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)
	fail := func(cause error) (func() error, error) {
		return nil, errors.Join(cause, file.Close())
	}
	info, err := file.Stat()
	if err != nil {
		return fail(fmt.Errorf("stat pinned WAL lifecycle gate: %w", err))
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return fail(fmt.Errorf("WAL lifecycle gate must be a private single-link regular file owned by the effective user"))
	}
	if err := file.Chmod(0600); err != nil {
		return fail(fmt.Errorf("secure pinned WAL lifecycle gate: %w", err))
	}
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		return fail(fmt.Errorf("lock pinned WAL lifecycle gate: %w", err))
	}
	if err := file.Sync(); err != nil {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		return fail(fmt.Errorf("sync pinned WAL lifecycle gate: %w", err))
	}
	if err := directory.sync(); err != nil {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		return fail(fmt.Errorf("sync pinned WAL lifecycle gate directory: %w", err))
	}
	return func() error {
		unlockErr := syscall.Flock(fd, syscall.LOCK_UN)
		closeErr := file.Close()
		return errors.Join(unlockErr, closeErr)
	}, nil
}
