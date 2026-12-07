//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const resourceRecoveryTaskConsumerWALGateRecoveryGuardNameV1 = ".wal-retention.readers.gate.recovery.guard"

func acquireResourceRecoveryTaskConsumerWALGateRecoveryGuardV1(directory string) (func() error, error) {
	path := filepath.Join(directory, resourceRecoveryTaskConsumerWALGateRecoveryGuardNameV1)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open WAL gate recovery guard: %w", err)
	}
	fail := func(cause error) (func() error, error) {
		return nil, errors.Join(cause, file.Close())
	}
	if err := file.Chmod(0600); err != nil {
		return fail(fmt.Errorf("secure WAL gate recovery guard: %w", err))
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return fail(fmt.Errorf("WAL gate recovery already in progress: %w", os.ErrExist))
		}
		return fail(fmt.Errorf("lock WAL gate recovery guard: %w", err))
	}
	if err := file.Sync(); err != nil {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		return fail(fmt.Errorf("sync WAL gate recovery guard: %w", err))
	}
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(directory); err != nil {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		return fail(fmt.Errorf("sync WAL gate recovery guard directory: %w", err))
	}
	return func() error {
		unlockErr := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		closeErr := file.Close()
		return errors.Join(unlockErr, closeErr)
	}, nil
}
