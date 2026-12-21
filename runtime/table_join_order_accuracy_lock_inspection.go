package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// JoinOrderAccuracyLockInspection describes the on-disk state of one
// cooperative snapshot lock. OwnerToken is populated only when the owner file
// can be read; callers should treat it as operational recovery evidence.
type JoinOrderAccuracyLockInspection struct {
	Path       string
	Exists     bool
	Empty      bool
	OwnerToken string
}

// JoinOrderAccuracyLocksInspection reports both the tracker-lifecycle lock and
// the per-operation snapshot-I/O lock for a snapshot path.
type JoinOrderAccuracyLocksInspection struct {
	SnapshotPath string
	Lifecycle    JoinOrderAccuracyLockInspection
	IO           JoinOrderAccuracyLockInspection
}

// InspectJoinOrderAccuracyLocks reads lock state without modifying the
// filesystem. A missing lock is reported as Exists=false. An existing empty
// directory is reported as Empty=true and can be considered for the explicit
// uninitialized-lock recovery API. A non-empty lock without a readable owner
// token is preserved as evidence and is not classified as recoverable.
func InspectJoinOrderAccuracyLocks(snapshotPath string) (JoinOrderAccuracyLocksInspection, error) {
	if snapshotPath == "" {
		return JoinOrderAccuracyLocksInspection{}, fmt.Errorf("Join accuracy snapshot path is required")
	}
	lifecycle, err := inspectJoinAccuracyLock(snapshotPath + ".lock")
	if err != nil {
		return JoinOrderAccuracyLocksInspection{}, fmt.Errorf("inspect lifecycle lock: %w", err)
	}
	ioLock, err := inspectJoinAccuracyLock(snapshotPath + ".io.lock")
	if err != nil {
		return JoinOrderAccuracyLocksInspection{}, fmt.Errorf("inspect snapshot I/O lock: %w", err)
	}
	return JoinOrderAccuracyLocksInspection{
		SnapshotPath: snapshotPath,
		Lifecycle: lifecycle,
		IO: ioLock,
	}, nil
}

func inspectJoinAccuracyLock(lockPath string) (JoinOrderAccuracyLockInspection, error) {
	result := JoinOrderAccuracyLockInspection{Path: lockPath}
	entries, err := os.ReadDir(lockPath)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.Exists = true
	result.Empty = len(entries) == 0
	if !result.Empty {
		ownerPath := filepath.Join(lockPath, "owner")
		info, statErr := os.Lstat(ownerPath)
		if statErr == nil && info.Mode().IsRegular() {
			token, readErr := os.ReadFile(ownerPath)
			if readErr != nil {
				return result, readErr
			}
			result.OwnerToken = string(token)
		} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return result, statErr
		}
	}
	return result, nil
}
