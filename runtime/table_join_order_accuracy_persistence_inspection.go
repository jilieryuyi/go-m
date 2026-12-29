package runtime

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// JoinOrderAccuracySnapshotFileInspection reports metadata and validation
// outcome for one snapshot slot. Error is diagnostic text, not a recovery
// instruction; invalid files are never modified by inspection.
type JoinOrderAccuracySnapshotFileInspection struct {
	Path       string
	Present    bool
	Valid      bool
	Size       int64
	ModifiedAt time.Time
	Generation uint64
	Error      string
}

// JoinOrderAccuracyPersistenceInspection combines lock state with the primary
// and previous snapshot-slot health. It is a read-only diagnostic snapshot;
// concurrent external writers may change the filesystem immediately after
// this function returns.
type JoinOrderAccuracyPersistenceInspection struct {
	SnapshotPath string
	Locks        JoinOrderAccuracyLocksInspection
	Primary      JoinOrderAccuracySnapshotFileInspection
	Previous     JoinOrderAccuracySnapshotFileInspection
}

// InspectJoinOrderAccuracyPersistence inspects the two cooperative lock
// directories and validates both persisted snapshot generations without
// acquiring locks or modifying files. Callers must quiesce writers if they
// require a point-in-time operational assessment.
func InspectJoinOrderAccuracyPersistence(snapshotPath string) (JoinOrderAccuracyPersistenceInspection, error) {
	if snapshotPath == "" {
		return JoinOrderAccuracyPersistenceInspection{}, fmt.Errorf("Join accuracy snapshot path is required")
	}
	locks, err := InspectJoinOrderAccuracyLocks(snapshotPath)
	if err != nil {
		return JoinOrderAccuracyPersistenceInspection{}, err
	}
	primary, err := inspectJoinAccuracySnapshotFile(snapshotPath)
	if err != nil {
		return JoinOrderAccuracyPersistenceInspection{}, fmt.Errorf("inspect primary snapshot: %w", err)
	}
	previous, err := inspectJoinAccuracySnapshotFile(snapshotPath + ".previous")
	if err != nil {
		return JoinOrderAccuracyPersistenceInspection{}, fmt.Errorf("inspect previous snapshot: %w", err)
	}
	return JoinOrderAccuracyPersistenceInspection{
		SnapshotPath: snapshotPath,
		Locks:        locks,
		Primary:      primary,
		Previous:     previous,
	}, nil
}

func inspectJoinAccuracySnapshotFile(path string) (JoinOrderAccuracySnapshotFileInspection, error) {
	result := JoinOrderAccuracySnapshotFileInspection{Path: path}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.Present = true
	result.Size = info.Size()
	result.ModifiedAt = info.ModTime()
	if !info.Mode().IsRegular() {
		result.Error = fmt.Sprintf("snapshot path is not a regular file (mode %s)", info.Mode())
		return result, nil
	}
	snapshot, err := readJoinAccuracySnapshotFile(path)
	if err != nil {
		result.Error = err.Error()
		return result, nil
	}
	result.Valid = true
	result.Generation = snapshot.Generation
	return result, nil
}
