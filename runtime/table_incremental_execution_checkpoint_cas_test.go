package runtime

import (
	"errors"
	"testing"
)

func TestIncrementalExecutionRunCheckpointUsesCrossInstanceCAS(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seed, err := NewTableIncrementalExecutionRun("checkpoint-cas-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Checkpoint(store); err != nil {
		t.Fatal(err)
	}
	if got := seed.CheckpointVersion(); got != 1 {
		t.Fatalf("seed checkpoint version = %d, want 1", got)
	}

	first, err := RestoreTableIncrementalExecutionRunFromVersionedStore(
		store, "checkpoint-cas-run", incrementalTestSchedule(), TableIncrementalExecutionRecoveryOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RestoreTableIncrementalExecutionRunFromVersionedStore(
		store, "checkpoint-cas-run", incrementalTestSchedule(), TableIncrementalExecutionRecoveryOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if first.CheckpointVersion() != 1 || second.CheckpointVersion() != 1 {
		t.Fatalf("restored versions = %d and %d, want 1", first.CheckpointVersion(), second.CheckpointVersion())
	}

	for _, run := range []*TableIncrementalExecutionRun{first, second} {
		task, ok, err := run.ClaimReadyTask()
		if err != nil || !ok || task.PlanNodeID != "source" {
			t.Fatalf("claim source = %#v, %v, %v", task, ok, err)
		}
		if err := run.CompleteTask("source", nil); err != nil {
			t.Fatal(err)
		}
	}

	if err := first.Checkpoint(store); err != nil {
		t.Fatalf("first writer checkpoint: %v", err)
	}
	if first.CheckpointVersion() != 2 {
		t.Fatalf("first writer version = %d, want 2", first.CheckpointVersion())
	}
	if err := second.Checkpoint(store); !errors.Is(err, ErrTableIncrementalExecutionSnapshotConflict) {
		t.Fatalf("stale writer error = %v, want typed revision conflict", err)
	}
	if second.CheckpointVersion() != 1 {
		t.Fatalf("stale writer advanced local version to %d, want 1", second.CheckpointVersion())
	}

	latest, revision, err := store.LoadVersioned("checkpoint-cas-run")
	if err != nil {
		t.Fatal(err)
	}
	if revision != 2 {
		t.Fatalf("stored revision = %d, want 2", revision)
	}
	if latest.Tasks[0].State != TableIncrementalTaskSucceeded {
		t.Fatalf("stored source state = %q, want succeeded", latest.Tasks[0].State)
	}
}

func TestIncrementalExecutionRunVersionedRestoreRejectsMissingSnapshot(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreTableIncrementalExecutionRunFromVersionedStore(
		store, "missing-versioned-run", incrementalTestSchedule(), TableIncrementalExecutionRecoveryOptions{},
	); err == nil {
		t.Fatal("expected missing versioned snapshot error")
	}
}
