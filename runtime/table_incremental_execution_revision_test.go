package runtime

import (
	"context"
	"errors"
	"testing"
	"sync"
)

func newIncrementalRevisionForTest(t *testing.T, cache *MemoryTableLineageResultCache, executionContext string) (*TableLineageRevisionCoordinator, *TableLineageRevision) {
	t.Helper()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), executionContext)
	if err != nil {
		t.Fatal(err)
	}
	return coordinator, revision
}

func TestIncrementalExecutionRunBindsRevisionAndCombinedCheckpoint(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	_, revision := newIncrementalRevisionForTest(t, cache, "incremental-checkpoint")
	run, err := NewTableIncrementalExecutionRun("run-checkpoint", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	store := NewMemoryTableIncrementalExecutionCheckpointStore()
	if err := run.CheckpointWithRevision(store, TableLineageRevisionCheckpointPrepared, map[string]string{"cursor": "partition-7"}); err != nil {
		t.Fatal(err)
	}
	checkpoint, found, err := store.LoadCheckpoint("run-checkpoint")
	if err != nil || !found {
		t.Fatalf("LoadCheckpoint = found %v, err %v", found, err)
	}
	if checkpoint.Run.RevisionExecutionContext != "incremental-checkpoint" ||
		checkpoint.Run.RevisionGeneration != revision.Generation() {
		t.Fatalf("run revision identity = (%q,%d)", checkpoint.Run.RevisionExecutionContext, checkpoint.Run.RevisionGeneration)
	}
	if checkpoint.Revision.State != TableLineageRevisionCheckpointPrepared ||
		checkpoint.Revision.Metadata["cursor"] != "partition-7" {
		t.Fatalf("revision checkpoint = %#v", checkpoint.Revision)
	}
	if _, err := RestoreTableIncrementalExecutionRun(checkpoint.Run, incrementalTestSchedule(), TableIncrementalExecutionRecoveryOptions{}); err == nil {
		t.Fatal("legacy restore accepted a revision-bound snapshot without adopting its generation")
	}
	checkpoint.Revision.Metadata["cursor"] = "mutated"
	reloaded, _, _ := store.LoadCheckpoint("run-checkpoint")
	if reloaded.Revision.Metadata["cursor"] != "partition-7" {
		t.Fatal("combined checkpoint store leaked metadata alias")
	}
}

func TestRestoreIncrementalExecutionRunWithRevisionAdoptsExactGeneration(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, revision := newIncrementalRevisionForTest(t, cache, "incremental-restore")
	run, err := NewTableIncrementalExecutionRun("run-restore", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	store := NewMemoryTableIncrementalExecutionCheckpointStore()
	if err := run.CheckpointWithRevision(store, TableLineageRevisionCheckpointPrepared, nil); err != nil {
		t.Fatal(err)
	}
	checkpoint, found, err := store.LoadCheckpoint("run-restore")
	if err != nil || !found {
		t.Fatalf("load checkpoint: found=%v err=%v", found, err)
	}
	generation := revision.Generation()
	revision.Cancel()

	restored, err := RestoreTableIncrementalExecutionRunWithRevision(context.Background(), checkpoint, incrementalTestSchedule(), coordinator, TableIncrementalExecutionRecoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	bound, ok := restored.BoundRevision()
	if !ok || bound.Generation() != generation {
		t.Fatalf("restored revision = %#v, want generation %d", bound, generation)
	}
	if current, ok := cache.CurrentRevisionGeneration("incremental-restore"); !ok || current != generation {
		t.Fatalf("cache generation = (%d,%v), want %d", current, ok, generation)
	}
}

func TestRestoreIncrementalExecutionRunWithRevisionRejectsStaleGeneration(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, revision := newIncrementalRevisionForTest(t, cache, "incremental-stale")
	run, err := NewTableIncrementalExecutionRun("run-stale", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	store := NewMemoryTableIncrementalExecutionCheckpointStore()
	if err := run.CheckpointWithRevision(store, TableLineageRevisionCheckpointPrepared, nil); err != nil {
		t.Fatal(err)
	}
	checkpoint, _, _ := store.LoadCheckpoint("run-stale")
	revision.Cancel()
	if _, err := coordinator.Begin(context.Background(), "incremental-stale"); err != nil {
		t.Fatal(err)
	}
	_, err = RestoreTableIncrementalExecutionRunWithRevision(context.Background(), checkpoint, incrementalTestSchedule(), coordinator, TableIncrementalExecutionRecoveryOptions{})
	if !errors.Is(err, ErrTableLineageRevisionCheckpointStale) {
		t.Fatalf("restore error = %v, want stale checkpoint", err)
	}
}

func TestIncrementalExecutionRunCancelWithRevisionFencesPublication(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	_, revision := newIncrementalRevisionForTest(t, cache, "incremental-cancel")
	run, err := NewTableIncrementalExecutionRun("run-cancel-revision", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	if err := run.CancelWithRevision(); err != nil {
		t.Fatal(err)
	}
	if run.Snapshot().State != TableIncrementalRunCancelled {
		t.Fatal("run state is not cancelled")
	}
	if err := revision.Publish([]TableLineageCacheEntry{{Key: "late", Value: true}}); !errors.Is(err, ErrTableLineageRevisionClosed) && !errors.Is(err, context.Canceled) {
		t.Fatalf("late publish error = %v", err)
	}
	if _, ok := cache.Get("late"); ok {
		t.Fatal("cancelled revision published a late result")
	}
}

func TestIncrementalExecutionRunCommitRequiresAllTasksSucceeded(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	_, revision := newIncrementalRevisionForTest(t, cache, "incremental-commit")
	run, err := NewTableIncrementalExecutionRun("run-commit", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	if _, err := run.CommitRevision([]TableLineageCacheEntry{{Key: "result", Value: 1}}, nil, "test"); err == nil {
		t.Fatal("commit succeeded while tasks were pending")
	}
	for {
		task, ok, err := run.ClaimReadyTask()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		if err := run.CompleteTask(task.PlanNodeID, nil); err != nil {
			t.Fatal(err)
		}
	}
	if run.Snapshot().State != TableIncrementalRunSucceeded {
		t.Fatalf("run state = %q", run.Snapshot().State)
	}
	if _, err := run.CommitRevision([]TableLineageCacheEntry{{Key: "result", Value: 42}}, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get("result"); !ok || value != 42 {
		t.Fatalf("committed cache result = (%v,%v)", value, ok)
	}
	if err := revision.Publish([]TableLineageCacheEntry{{Key: "late", Value: 99}}); !errors.Is(err, ErrTableLineageRevisionClosed) {
		t.Fatalf("publish after commit error = %v", err)
	}
}


func TestIncrementalExecutionRunAbortRevisionAfterFailure(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	_, revision := newIncrementalRevisionForTest(t, cache, "incremental-failure")
	run, err := NewTableIncrementalExecutionRun("run-failure", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	task, ok, err := run.ClaimReadyTask()
	if err != nil || !ok {
		t.Fatalf("ClaimReadyTask = (%v,%v)", ok, err)
	}
	if err := run.CompleteTask(task.PlanNodeID, errors.New("source failed")); err != nil {
		t.Fatal(err)
	}
	// Complete unrelated branches to make the DAG reach its failed terminal state.
	for {
		task, ok, err = run.ClaimReadyTask()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		if err := run.CompleteTask(task.PlanNodeID, nil); err != nil {
			t.Fatal(err)
		}
	}
	if run.Snapshot().State != TableIncrementalRunFailed {
		t.Fatalf("run state = %q", run.Snapshot().State)
	}
	if err := run.AbortRevision(); err != nil {
		t.Fatal(err)
	}
	store := NewMemoryTableIncrementalExecutionCheckpointStore()
	if err := run.CheckpointWithRevision(store, TableLineageRevisionCheckpointCancelled, map[string]string{"reason": "task_failure"}); err != nil {
		t.Fatal(err)
	}
	checkpoint, found, err := store.LoadCheckpoint("run-failure")
	if err != nil || !found {
		t.Fatalf("LoadCheckpoint = found %v, err %v", found, err)
	}
	if checkpoint.Run.State != TableIncrementalRunFailed || checkpoint.Revision.State != TableLineageRevisionCheckpointCancelled {
		t.Fatalf("failed run checkpoint mismatch: run=%q revision=%q", checkpoint.Run.State, checkpoint.Revision.State)
	}
}


func TestCombinedCheckpointStoreRejectsIdentityRebindingAndTerminalReopen(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	_, revision := newIncrementalRevisionForTest(t, cache, "checkpoint-identity")
	run, err := NewTableIncrementalExecutionRun("checkpoint-identity-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.BindRevision(revision); err != nil {
		t.Fatal(err)
	}
	store := NewMemoryTableIncrementalExecutionCheckpointStore()
	if err := run.CheckpointWithRevision(store, TableLineageRevisionCheckpointRunning, nil); err != nil {
		t.Fatal(err)
	}

	checkpoint, found, err := store.LoadCheckpoint("checkpoint-identity-run")
	if err != nil || !found {
		t.Fatalf("LoadCheckpoint = found %v, err %v", found, err)
	}
	checkpoint.Revision.Generation++
	if err := store.SaveCheckpoint(checkpoint); !errors.Is(err, ErrTableIncrementalExecutionCheckpointConflict) {
		t.Fatalf("identity rebinding error = %v", err)
	}

	// A terminal revision checkpoint cannot be replaced with a resumable one.
	if err := run.CancelWithRevision(); err != nil {
		t.Fatal(err)
	}
	checkpoint, _, _ = store.LoadCheckpoint("checkpoint-identity-run")
	checkpoint.Run = run.Snapshot()
	checkpoint.Run.State = TableIncrementalRunCancelled
	checkpoint.Revision.State = TableLineageRevisionCheckpointCancelled
	if err := store.SaveCheckpoint(checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint, _, _ = store.LoadCheckpoint("checkpoint-identity-run")
	checkpoint.Run.State = TableIncrementalRunPending
	checkpoint.Revision.State = TableLineageRevisionCheckpointRunning
	if err := store.SaveCheckpoint(checkpoint); !errors.Is(err, ErrTableIncrementalExecutionCheckpointConflict) {
		t.Fatalf("terminal checkpoint reopen error = %v", err)
	}
}


func TestCombinedCheckpointStoreCompareAndSwapRejectsStaleWriters(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	_, revision := newIncrementalRevisionForTest(t, cache, "checkpoint-cas")
	run, err := NewTableIncrementalExecutionRun("checkpoint-cas-run", incrementalTestSchedule())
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
	store := NewMemoryTableIncrementalExecutionCheckpointStore()
	if err := store.CompareAndSwapCheckpoint(checkpoint, 0); err != nil {
		t.Fatal(err)
	}
	saved, found, err := store.LoadCheckpoint("checkpoint-cas-run")
	if err != nil || !found {
		t.Fatalf("LoadCheckpoint = found %v, err %v", found, err)
	}
	if saved.Version != 1 {
		t.Fatalf("initial checkpoint version = %d, want 1", saved.Version)
	}

	const writers = 24
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	conflicts := 0
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := store.CompareAndSwapCheckpoint(saved, saved.Version)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrTableIncrementalExecutionCheckpointConflict):
				conflicts++
			default:
				t.Errorf("CompareAndSwapCheckpoint error = %v", err)
			}
		}()
	}
	wg.Wait()
	if successes != 1 || conflicts != writers-1 {
		t.Fatalf("CAS outcomes: successes=%d conflicts=%d", successes, conflicts)
	}
	final, found, err := store.LoadCheckpoint("checkpoint-cas-run")
	if err != nil || !found {
		t.Fatalf("final LoadCheckpoint = found %v, err %v", found, err)
	}
	if final.Version != 2 {
		t.Fatalf("final checkpoint version = %d, want 2", final.Version)
	}
}
