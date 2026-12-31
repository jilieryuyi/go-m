package runtime

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
)

// RecoverUninitializedStaleJoinOrderAccuracyLock removes a lifecycle lock
// directory left behind if a process exited after creating the directory but
// before writing its owner token. Recovery is deliberately separate from
// token-based recovery: it requires explicit operator confirmation and accepts
// only a directory that is still empty after atomic quarantine.
func RecoverUninitializedStaleJoinOrderAccuracyLock(snapshotPath string, confirmedNoActiveWriter bool) error {
	if snapshotPath == "" {
		return fmt.Errorf("Join accuracy snapshot path is required")
	}
	if !confirmedNoActiveWriter {
		return fmt.Errorf("refusing uninitialized Join accuracy lock recovery without explicit no-active-writer confirmation")
	}
	return recoverUninitializedJoinAccuracyLock(snapshotPath + ".lock")
}

// RecoverUninitializedStaleJoinOrderAccuracyIOLock handles the equivalent
// crash window for the per-operation snapshot I/O lock.
func RecoverUninitializedStaleJoinOrderAccuracyIOLock(snapshotPath string, confirmedNoActiveWriter bool) error {
	if snapshotPath == "" {
		return fmt.Errorf("Join accuracy snapshot path is required")
	}
	if !confirmedNoActiveWriter {
		return fmt.Errorf("refusing uninitialized Join accuracy I/O lock recovery without explicit no-active-writer confirmation")
	}
	return recoverUninitializedJoinAccuracyLock(snapshotPath + ".io.lock")
}

func recoverUninitializedJoinAccuracyLock(lockPath string) (retErr error) {
	releaseClaim, err := claimJoinAccuracyRecovery(lockPath)
	if err != nil {
		return err
	}
	defer func() {
		if err := releaseClaim(); err != nil && retErr == nil {
			retErr = err
		}
	}()
	entries, err := os.ReadDir(lockPath)
	if err != nil {
		return fmt.Errorf("inspect uninitialized Join accuracy lock: %w", err)
	}
	if len(entries) != 0 {
		return fmt.Errorf("Join accuracy lock is not uninitialized: expected an empty directory, found %d entries", len(entries))
	}

	var suffix [12]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("generate Join accuracy lock quarantine name: %w", err)
	}
	quarantine := lockPath + ".recovery-" + hex.EncodeToString(suffix[:])
	if err := os.Rename(lockPath, quarantine); err != nil {
		return fmt.Errorf("quarantine uninitialized Join accuracy lock: %w", err)
	}

	quarantinedEntries, inspectErr := os.ReadDir(quarantine)
	if inspectErr == nil && len(quarantinedEntries) == 0 {
		if removeErr := os.Remove(quarantine); removeErr == nil {
			return nil
		} else {
			return fmt.Errorf("remove quarantined uninitialized Join accuracy lock %q: %w", quarantine, removeErr)
		}
	}

	if inspectErr == nil {
		inspectErr = fmt.Errorf("quarantined lock is no longer empty; found %d entries", len(quarantinedEntries))
	}
	restoreErr := os.Rename(quarantine, lockPath)
	if restoreErr != nil {
		return errors.Join(
			fmt.Errorf("refusing uninitialized Join accuracy lock recovery: %w", inspectErr),
			fmt.Errorf("restore quarantined Join accuracy lock: %w", restoreErr),
		)
	}
	return fmt.Errorf("refusing uninitialized Join accuracy lock recovery: %w", inspectErr)
}
