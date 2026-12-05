package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCombinedFileStoreRoundTripAndCompareAndSwap(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "combined")
	cache := NewMemoryTableLineageResultCache()
	_, revision := newIncrementalRevisionForTest(t, cache, "combined-file")
	run, err := NewTableIncrementalExecutionRun("combined-file-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	revisionCheckpoint, err := revision.Checkpoint(TableLineageRevisionCheckpointRunning, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := TableIncrementalExecutionCheckpoint{Run: run.Snapshot(), Revision: revisionCheckpoint}

	store, err := NewTableIncrementalExecutionCombinedFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwapCheckpoint(checkpoint, 0); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := store.LoadCheckpoint(checkpoint.Run.RunID)
	if err != nil || !found {
		t.Fatalf("LoadCheckpoint = found %v, err %v", found, err)
	}
	if loaded.Version != 1 {
		t.Fatalf("initial version = %d, want 1", loaded.Version)
	}
	if loaded.Run.RunID != checkpoint.Run.RunID ||
		loaded.Revision.ExecutionContext != checkpoint.Revision.ExecutionContext ||
		loaded.Revision.Generation != checkpoint.Revision.Generation {
		t.Fatalf("combined checkpoint identity changed: %#v", loaded)
	}

	reopened, err := NewTableIncrementalExecutionCombinedFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.CompareAndSwapCheckpoint(loaded, 0); !errors.Is(err, ErrTableIncrementalExecutionCheckpointConflict) {
		t.Fatalf("stale CAS error = %v, want conflict", err)
	}
	if err := reopened.CompareAndSwapCheckpoint(loaded, 1); err != nil {
		t.Fatal(err)
	}
	latest, found, err := reopened.LoadCheckpoint(checkpoint.Run.RunID)
	if err != nil || !found {
		t.Fatalf("reopened LoadCheckpoint = found %v, err %v", found, err)
	}
	if latest.Version != 2 {
		t.Fatalf("latest version = %d, want 2", latest.Version)
	}
}

func TestCombinedFileStoreRejectsCorruptCheckpointWithoutOverwriting(t *testing.T) {
	directory := t.TempDir()
	cache := NewMemoryTableLineageResultCache()
	_, revision := newIncrementalRevisionForTest(t, cache, "combined-corrupt")
	run, err := NewTableIncrementalExecutionRun("combined-corrupt-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	revisionCheckpoint, err := revision.Checkpoint(TableLineageRevisionCheckpointRunning, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := TableIncrementalExecutionCheckpoint{Run: run.Snapshot(), Revision: revisionCheckpoint}
	store, err := NewTableIncrementalExecutionCombinedFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCheckpoint(checkpoint); err != nil {
		t.Fatal(err)
	}
	path := store.path(checkpoint.Run.RunID)
	if err := os.WriteFile(path, []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.LoadCheckpoint(checkpoint.Run.RunID); err == nil ||
		!strings.Contains(err.Error(), "decode combined execution checkpoint envelope") {
		t.Fatalf("corrupt load error = %v", err)
	}
	if err := store.SaveCheckpoint(checkpoint); err == nil {
		t.Fatal("save over corrupt checkpoint should fail closed")
	}
}
