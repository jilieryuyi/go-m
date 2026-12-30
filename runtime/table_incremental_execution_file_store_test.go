package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIncrementalExecutionFileStoreRoundTripAndDetachedLoad(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "checkpoints")
	store, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("file-store/../run-1", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := run.ClaimReadyTask(); err != nil || !ok {
		t.Fatal("expected ready task")
	}
	if err := run.CompleteTask("source", nil); err != nil {
		t.Fatal(err)
	}
	want := run.Snapshot()
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(want.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RunID != want.RunID || got.ScheduleFingerprint != want.ScheduleFingerprint || len(got.Tasks) != len(want.Tasks) {
		t.Fatalf("loaded snapshot differs: got %#v want %#v", got, want)
	}
	restored, err := RestoreTableIncrementalExecutionRun(got, incrementalTestSchedule(), TableIncrementalExecutionRecoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	next, ok, err := restored.ClaimReadyTask()
	if err != nil || !ok || next.PlanNodeID != "left" {
		t.Fatalf("restored file-backed run claim = %#v, %v, %v", next, ok, err)
	}
	got.Tasks[0].PlanNodeID = "mutated"
	again, err := store.Load(want.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Tasks[0].PlanNodeID == "mutated" {
		t.Fatal("load returned mutable store-owned data")
	}
}

func TestIncrementalExecutionFileStoreRejectsCorruptionAndUnknownVersion(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("corrupt-me", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	path := store.snapshotPath(snapshot.RunID)
	if err := os.WriteFile(path, []byte(`{"version":99,"payload":{},"checksum":"bad"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = store.Load(snapshot.RunID)
	if err == nil || !strings.Contains(err.Error(), "unsupported execution snapshot file version") {
		t.Fatalf("load error = %v, want unsupported version", err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"payload":{"runId":"corrupt-me"},"checksum":"bad"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = store.Load(snapshot.RunID)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("load error = %v, want checksum mismatch", err)
	}
}

func TestIncrementalExecutionFileStoreRejectsInvalidSnapshot(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = store.Save(TableIncrementalExecutionRunSnapshot{RunID: "invalid", State: TableIncrementalRunSucceeded})
	if err == nil || !strings.Contains(err.Error(), "invalid execution snapshot") {
		t.Fatalf("save error = %v, want invalid snapshot", err)
	}
	if _, err := store.Load("missing"); err == nil {
		t.Fatal("expected missing snapshot error")
	}
	if _, err := NewTableIncrementalExecutionFileStore(""); err == nil {
		t.Fatal("expected empty directory error")
	}
}

func TestIncrementalExecutionFileStoreRevisionCompareAndSwap(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("revision-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()

	revision, err := store.SaveIfRevision(snapshot, 0)
	if err != nil || revision != 1 {
		t.Fatalf("first SaveIfRevision = %d, %v; want revision 1", revision, err)
	}
	loaded, loadedRevision, err := store.LoadVersioned(snapshot.RunID)
	if err != nil || loadedRevision != 1 {
		t.Fatalf("LoadVersioned revision = %d, %v; want 1", loadedRevision, err)
	}

	if _, err := store.SaveIfRevision(loaded, 0); err == nil || !strings.Contains(err.Error(), "revision conflict") {
		t.Fatalf("stale write error = %v, want revision conflict", err)
	}
	revision, err = store.SaveIfRevision(loaded, 1)
	if err != nil || revision != 2 {
		t.Fatalf("second SaveIfRevision = %d, %v; want revision 2", revision, err)
	}
	_, revision, err = store.LoadVersioned(snapshot.RunID)
	if err != nil || revision != 2 {
		t.Fatalf("final LoadVersioned revision = %d, %v; want 2", revision, err)
	}
}

func TestIncrementalExecutionFileStoreSerializesConcurrentRevisionWriters(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("concurrent-revision", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()
	if _, err := store.SaveIfRevision(snapshot, 0); err != nil {
		t.Fatal(err)
	}

	const writers = 12
	var wg sync.WaitGroup
	successes := make(chan uint64, writers)
	conflicts := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			revision, err := store.SaveIfRevision(snapshot, 1)
			if err != nil {
				conflicts <- err
				return
			}
			successes <- revision
		}()
	}
	wg.Wait()
	close(successes)
	close(conflicts)
	if len(successes) != 1 || len(conflicts) != writers-1 {
		t.Fatalf("successful writers = %d, conflicts = %d; want 1 and %d", len(successes), len(conflicts), writers-1)
	}
	for revision := range successes {
		if revision != 2 {
			t.Fatalf("winning revision = %d, want 2", revision)
		}
	}
	for err := range conflicts {
		if !strings.Contains(err.Error(), "revision conflict") {
			t.Fatalf("unexpected writer error: %v", err)
		}
	}
}

func TestIncrementalExecutionFileStoreCoordinatesIndependentInstances(t *testing.T) {
	directory := t.TempDir()
	seed, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("cross-instance", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()
	if _, err := seed.SaveIfRevision(snapshot, 0); err != nil {
		t.Fatal(err)
	}

	const writers = 8
	var wg sync.WaitGroup
	successes := make(chan uint64, writers)
	conflicts := make(chan error, writers)
	for i := 0; i < writers; i++ {
		store, err := NewTableIncrementalExecutionFileStore(directory)
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func(store *TableIncrementalExecutionFileStore) {
			defer wg.Done()
			revision, err := store.SaveIfRevision(snapshot, 1)
			if err != nil {
				conflicts <- err
				return
			}
			successes <- revision
		}(store)
	}
	wg.Wait()
	close(successes)
	close(conflicts)
	if len(successes) != 1 || len(conflicts) != writers-1 {
		t.Fatalf("independent instances: successes=%d conflicts=%d; want 1 and %d", len(successes), len(conflicts), writers-1)
	}
	for revision := range successes {
		if revision != 2 {
			t.Fatalf("winning revision = %d, want 2", revision)
		}
	}
	for err := range conflicts {
		if !strings.Contains(err.Error(), "revision conflict") {
			t.Fatalf("unexpected writer error: %v", err)
		}
	}
}

func TestIncrementalExecutionFileStoreHistoryAndRestore(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("history-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	initial := run.Snapshot()
	if revision, err := store.SaveIfRevision(initial, 0); err != nil || revision != 1 {
		t.Fatalf("save initial = %d, %v; want revision 1", revision, err)
	}

	task, ok, err := run.ClaimReadyTask()
	if err != nil || !ok {
		t.Fatalf("claim task = %#v, %v, %v", task, ok, err)
	}
	if err := run.CompleteTask(task.PlanNodeID, nil); err != nil {
		t.Fatal(err)
	}
	advanced := run.Snapshot()
	if revision, err := store.SaveIfRevision(advanced, 1); err != nil || revision != 2 {
		t.Fatalf("save advanced = %d, %v; want revision 2", revision, err)
	}

	revisions, err := store.ListRevisions(initial.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 2 || revisions[0] != 1 || revisions[1] != 2 {
		t.Fatalf("history revisions = %v; want [1 2]", revisions)
	}
	historical, err := store.LoadRevision(initial.RunID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if historical.State != initial.State || len(historical.Tasks) != len(initial.Tasks) {
		t.Fatalf("revision 1 differs from original snapshot: got %#v want %#v", historical, initial)
	}

	restoredRevision, err := store.RestoreRevision(initial.RunID, 1, 2)
	if err != nil || restoredRevision != 3 {
		t.Fatalf("restore revision = %d, %v; want new revision 3", restoredRevision, err)
	}
	latest, latestRevision, err := store.LoadVersioned(initial.RunID)
	if err != nil || latestRevision != 3 {
		t.Fatalf("latest revision = %d, %v; want 3", latestRevision, err)
	}
	if latest.State != initial.State {
		t.Fatalf("restored latest state = %q, want historical state %q", latest.State, initial.State)
	}
	revisions, err = store.ListRevisions(initial.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 3 || revisions[2] != 3 {
		t.Fatalf("history after restore = %v; want [1 2 3]", revisions)
	}
}

func TestIncrementalExecutionFileStoreHistoryIsIsolatedByRunID(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, runID := range []string{"history-a", "history-b"} {
		run, err := NewTableIncrementalExecutionRun(runID, incrementalTestSchedule())
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Save(run.Snapshot()); err != nil {
			t.Fatal(err)
		}
	}
	for _, runID := range []string{"history-a", "history-b"} {
		revisions, err := store.ListRevisions(runID)
		if err != nil {
			t.Fatal(err)
		}
		if len(revisions) != 1 || revisions[0] != 1 {
			t.Fatalf("%s revisions = %v; want [1]", runID, revisions)
		}
	}
}

func TestIncrementalExecutionFileStoreAuditAndRetention(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("retention-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()
	for i := 0; i < 4; i++ {
		if err := store.Save(snapshot); err != nil {
			t.Fatalf("save revision %d: %v", i+1, err)
		}
	}
	audit, err := store.Audit(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if audit.LatestRevision != 4 || audit.HistoryCount != 4 {
		t.Fatalf("audit = %#v; want latest 4 and four history entries", audit)
	}
	removed, err := store.PruneHistory(snapshot.RunID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 || removed[0] != 1 || removed[1] != 2 {
		t.Fatalf("pruned revisions = %v; want [1 2]", removed)
	}
	audit, err = store.Audit(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if audit.LatestRevision != 4 || audit.HistoryCount != 2 || audit.HistoryRevisions[0] != 3 || audit.HistoryRevisions[1] != 4 {
		t.Fatalf("post-prune audit = %#v; want revisions [3 4]", audit)
	}
	if _, err := store.LoadRevision(snapshot.RunID, 1); err == nil {
		t.Fatal("pruned revision 1 should no longer be readable")
	}
	if _, err := store.PruneHistory(snapshot.RunID, 0); err == nil {
		t.Fatal("retention must reject keepLatest=0")
	}
}

func TestIncrementalExecutionFileStoreRetentionValidatesBeforeDeleting(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("retention-corrupt", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := store.Save(run.Snapshot()); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(store.historyPath(run.Snapshot().RunID, 2), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PruneHistory(run.Snapshot().RunID, 1); err == nil {
		t.Fatal("prune should reject corrupt history")
	}
	if _, err := os.Stat(store.historyPath(run.Snapshot().RunID, 1)); err != nil {
		t.Fatalf("revision 1 was deleted before corruption was detected: %v", err)
	}
	if _, err := store.Audit(run.Snapshot().RunID); err == nil {
		t.Fatal("audit should reject corrupt history")
	}
}

func TestIncrementalExecutionFileStoreInspectAndCleanupTemporaryFiles(t *testing.T) {
	directory := t.TempDir()
	store, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("recovery-inspect", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(run.Snapshot()); err != nil {
		t.Fatal(err)
	}

	rootTemp := filepath.Join(directory, ".checkpoint-orphan.tmp")
	historyDir := store.historyDirectory(run.Snapshot().RunID)
	historyTemp := filepath.Join(historyDir, ".history-orphan.tmp")
	freshTemp := filepath.Join(historyDir, ".history-fresh.tmp")
	for _, path := range []string{rootTemp, historyTemp, freshTemp} {
		if err := os.WriteFile(path, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, path := range []string{rootTemp, historyTemp} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	lockPath := store.snapshotPath(run.Snapshot().RunID) + ".lock"
	if err := os.WriteFile(lockPath, []byte(`{"version":1,"lockId":"diagnostic-lock","pid":123,"createdAt":"2026-12-05T00:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	inspection, err := store.InspectRecovery(run.Snapshot().RunID)
	if err != nil {
		t.Fatal(err)
	}
	if !inspection.LockPresent || !strings.Contains(inspection.LockContents, `"pid":123`) {
		t.Fatalf("lock inspection = %#v; want lock details", inspection)
	}
	if len(inspection.TemporaryFiles) != 2 {
		t.Fatalf("per-run temporary files = %v; want 2", inspection.TemporaryFiles)
	}
	if len(inspection.GlobalTemporaryFiles) != 1 || inspection.GlobalTemporaryFiles[0] != rootTemp {
		t.Fatalf("global temporary files = %v; want only %q", inspection.GlobalTemporaryFiles, rootTemp)
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}

	removed, err := store.CleanupTemporaryFiles(run.Snapshot().RunID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != historyTemp {
		t.Fatalf("removed files = %v; want only old per-run history temp %q", removed, historyTemp)
	}
	if _, err := os.Stat(freshTemp); err != nil {
		t.Fatalf("fresh temp file should remain: %v", err)
	}
	if _, err := os.Stat(rootTemp); err != nil {
		t.Fatalf("shared temp file must not be removed by a per-run cleanup: %v", err)
	}
	if _, err := os.Stat(store.snapshotPath(run.Snapshot().RunID)); err != nil {
		t.Fatalf("latest checkpoint was removed: %v", err)
	}
	if _, err := os.Stat(store.historyPath(run.Snapshot().RunID, 1)); err != nil {
		t.Fatalf("history checkpoint was removed: %v", err)
	}
	if _, err := store.CleanupTemporaryFiles(run.Snapshot().RunID, 0); err == nil {
		t.Fatal("cleanup should reject non-positive age")
	}
}

func TestIncrementalExecutionFileStoreCleanupDoesNotDeleteRecentTemporaryFiles(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("recovery-recent", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(run.Snapshot()); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(store.directory, ".checkpoint-recent.tmp")
	if err := os.WriteFile(temp, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	removed, err := store.CleanupTemporaryFiles(run.Snapshot().RunID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 0 {
		t.Fatalf("removed = %v; want none", removed)
	}
	if _, err := os.Stat(temp); err != nil {
		t.Fatalf("recent temp was removed: %v", err)
	}
}

func TestIncrementalExecutionFileStoreCleanupIsolatedByRunID(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := NewTableIncrementalExecutionRun("cleanup-first", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewTableIncrementalExecutionRun("cleanup-second", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(first.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(second.Snapshot()); err != nil {
		t.Fatal(err)
	}
	firstTemp := filepath.Join(store.historyDirectory(first.Snapshot().RunID), ".history-first.tmp")
	secondTemp := filepath.Join(store.historyDirectory(second.Snapshot().RunID), ".history-second.tmp")
	for _, path := range []string{firstTemp, secondTemp} {
		if err := os.WriteFile(path, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-2 * time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := store.CleanupTemporaryFiles(first.Snapshot().RunID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != firstTemp {
		t.Fatalf("removed = %v; want only %q", removed, firstTemp)
	}
	if _, err := os.Stat(secondTemp); err != nil {
		t.Fatalf("cleanup for first run removed second run's temp file: %v", err)
	}
}

func TestIncrementalExecutionFileStoreLockMetadataAndOwnershipGuard(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := store.acquireRunLock("lock-owner")
	if err != nil {
		t.Fatal(err)
	}
	info, err := store.InspectRunLock("lock-owner")
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != 1 || info.LockID == "" || info.PID != os.Getpid() || info.CreatedAt.IsZero() {
		t.Fatalf("invalid lock metadata: %#v", info)
	}
	lockPath := store.snapshotPath("lock-owner") + ".lock"
	replacement := []byte(`{"version":1,"lockId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","pid":999,"createdAt":"2026-12-05T00:00:00Z"}`)
	if err := os.WriteFile(lockPath, replacement, 0o600); err != nil {
		t.Fatal(err)
	}
	unlock()
	current, err := store.InspectRunLock("lock-owner")
	if err != nil {
		t.Fatalf("replacement lock was removed by old owner: %v", err)
	}
	if current.LockID != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("lock owner changed unexpectedly: %#v", current)
	}
	releaseArtifacts, err := filepath.Glob(lockPath + ".release.*")
	if err != nil {
		t.Fatal(err)
	}
	if len(releaseArtifacts) != 0 {
		t.Fatalf("replacement lock was not restored cleanly: %v", releaseArtifacts)
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InspectRunLock("lock-owner"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected absent lock, got %v", err)
	}
}

func TestIncrementalExecutionFileStoreRepairsUnpublishedHistoryAfterInterruptedCheckpoint(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("interrupted-history-run", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}

	latestPath := store.snapshotPath(snapshot.RunID)
	previousLatest, err := os.ReadFile(latestPath)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a crash after revision 2 is durably written to history but
	// before the latest-snapshot pointer is published.
	if err := store.saveLocked(snapshot, 2); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(latestPath, previousLatest, 0o600); err != nil {
		t.Fatal(err)
	}

	audit, err := store.Audit(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if audit.LatestRevision != 1 || len(audit.UnpublishedRevisions) != 1 || audit.UnpublishedRevisions[0] != 2 {
		t.Fatalf("audit = %#v; want latest 1 and unpublished [2]", audit)
	}

	repaired, err := store.RepairUnpublishedHistory(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(repaired) != 1 || repaired[0] != 2 {
		t.Fatalf("repaired revisions = %v; want [2]", repaired)
	}
	if _, err := os.Stat(store.historyPath(snapshot.RunID, 2)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unpublished revision 2 still exists: %v", err)
	}

	next, err := store.SaveIfRevision(snapshot, 1)
	if err != nil {
		t.Fatalf("retry checkpoint after repair: %v", err)
	}
	if next != 2 {
		t.Fatalf("retry revision = %d, want 2", next)
	}
	audit, err = store.Audit(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if audit.LatestRevision != 2 || len(audit.UnpublishedRevisions) != 0 {
		t.Fatalf("post-repair audit = %#v; want published revision 2 and no orphan", audit)
	}
}

func TestIncrementalExecutionFileStoreRejectsGapsInCheckpointHistory(t *testing.T) {
	for _, operation := range []string{"audit", "prune"} {
		t.Run(operation, func(t *testing.T) {
			store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			run, err := NewTableIncrementalExecutionRun("history-gap-"+operation, incrementalTestSchedule())
			if err != nil {
				t.Fatal(err)
			}
			snapshot := run.Snapshot()
			for i := 0; i < 3; i++ {
				if err := store.Save(snapshot); err != nil {
					t.Fatalf("save revision %d: %v", i+1, err)
				}
			}
			if err := os.Remove(store.historyPath(snapshot.RunID, 2)); err != nil {
				t.Fatal(err)
			}

			switch operation {
			case "audit":
				if _, err := store.Audit(snapshot.RunID); err == nil || !strings.Contains(err.Error(), "revision gap") {
					t.Fatalf("audit error = %v; want revision gap", err)
				}
			case "prune":
				if _, err := store.PruneHistory(snapshot.RunID, 1); err == nil || !strings.Contains(err.Error(), "revision gap") {
					t.Fatalf("prune error = %v; want revision gap", err)
				}
				if _, err := os.Stat(store.historyPath(snapshot.RunID, 1)); err != nil {
					t.Fatalf("prune deleted revision 1 before rejecting history gap: %v", err)
				}
			}
		})
	}
}

func TestIncrementalExecutionFileStoreIndependentInstancesRaceCAS(t *testing.T) {
	directory := t.TempDir()
	seed, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("independent-store-cas-race", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()
	if err := seed.Save(snapshot); err != nil {
		t.Fatal(err)
	}

	const contenders = 16
	stores := make([]*TableIncrementalExecutionFileStore, contenders)
	for i := range stores {
		stores[i], err = NewTableIncrementalExecutionFileStore(directory)
		if err != nil {
			t.Fatal(err)
		}
	}
	start := make(chan struct{})
	type outcome struct {
		revision uint64
		err      error
	}
	outcomes := make(chan outcome, contenders)
	var wg sync.WaitGroup
	for i := range stores {
		wg.Add(1)
		go func(store *TableIncrementalExecutionFileStore) {
			defer wg.Done()
			<-start
			revision, err := store.SaveIfRevision(snapshot, 1)
			outcomes <- outcome{revision: revision, err: err}
		}(stores[i])
	}
	close(start)
	wg.Wait()
	close(outcomes)

	successes, conflicts := 0, 0
	for result := range outcomes {
		switch {
		case result.err == nil:
			successes++
			if result.revision != 2 {
				t.Errorf("successful revision = %d, want 2", result.revision)
			}
		case errors.Is(result.err, ErrTableIncrementalExecutionSnapshotConflict):
			conflicts++
		default:
			t.Errorf("unexpected CAS error: %v", result.err)
		}
	}
	if successes != 1 || conflicts != contenders-1 {
		t.Fatalf("successes=%d conflicts=%d; want 1 and %d", successes, conflicts, contenders-1)
	}

	latest, revision, err := seed.LoadVersioned(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if revision != 2 || latest.RunID != snapshot.RunID {
		t.Fatalf("persisted revision=%d snapshot=%q; want revision 2 for %q", revision, latest.RunID, snapshot.RunID)
	}
	revisions, err := seed.ListRevisions(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 2 || revisions[0] != 1 || revisions[1] != 2 {
		t.Fatalf("history revisions=%v; want [1 2]", revisions)
	}
	if _, err := os.Stat(seed.snapshotPath(snapshot.RunID) + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("run lock remains after CAS race: %v", err)
	}
}

func TestIncrementalExecutionFileStoreCASConflictReleasesLock(t *testing.T) {
	directory := t.TempDir()
	first, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("cas-conflict-lock-release", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()
	if err := first.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := first.SaveIfRevision(snapshot, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := second.SaveIfRevision(snapshot, 1); !errors.Is(err, ErrTableIncrementalExecutionSnapshotConflict) {
		t.Fatalf("stale CAS error = %v; want snapshot conflict", err)
	}
	if _, err := second.SaveIfRevision(snapshot, 2); err != nil {
		t.Fatalf("fresh CAS after conflict did not acquire released lock: %v", err)
	}
}

func TestIncrementalExecutionFileStoreCrossProcessCAS(t *testing.T) {
	directory := t.TempDir()
	store, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	run, err := NewTableIncrementalExecutionRun("cross-process-cas-race", incrementalTestSchedule())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := run.Snapshot()
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}

	const contenders = 8
	gate := filepath.Join(directory, "start-gate")
	commands := make([]*exec.Cmd, 0, contenders)
	outputs := make([]*strings.Builder, 0, contenders)
	for i := 0; i < contenders; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestIncrementalExecutionFileStoreCASProcessHelper$")
		cmd.Env = append(os.Environ(),
			"GO_M_CAS_HELPER_DIR="+directory,
			"GO_M_CAS_HELPER_RUN="+snapshot.RunID,
			"GO_M_CAS_HELPER_GATE="+gate,
		)
		var output strings.Builder
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Start(); err != nil {
			for _, started := range commands {
				_ = started.Process.Kill()
				_, _ = started.Process.Wait()
			}
			t.Fatalf("start CAS helper process: %v", err)
		}
		commands = append(commands, cmd)
		outputs = append(outputs, &output)
	}
	if err := os.WriteFile(gate, []byte("go"), 0o600); err != nil {
		for _, started := range commands {
			_ = started.Process.Kill()
			_, _ = started.Process.Wait()
		}
		t.Fatal(err)
	}

	successes, conflicts := 0, 0
	for i, cmd := range commands {
		err := cmd.Wait()
		if err == nil {
			successes++
			continue
		}
		exitErr, ok := err.(*exec.ExitError)
		if ok && exitErr.ExitCode() == 10 {
			conflicts++
			continue
		}
		t.Errorf("helper process %d failed: %v; output: %s", i, err, outputs[i].String())
	}
	if successes != 1 || conflicts != contenders-1 {
		t.Fatalf("cross-process successes=%d conflicts=%d; want 1 and %d", successes, conflicts, contenders-1)
	}
	_, revision, err := store.LoadVersioned(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if revision != 2 {
		t.Fatalf("persisted revision=%d; want 2", revision)
	}
	revisions, err := store.ListRevisions(snapshot.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 2 || revisions[0] != 1 || revisions[1] != 2 {
		t.Fatalf("cross-process history=%v; want [1 2]", revisions)
	}
}

func TestIncrementalExecutionFileStoreCASProcessHelper(t *testing.T) {
	directory := os.Getenv("GO_M_CAS_HELPER_DIR")
	if directory == "" {
		return
	}
	runID := os.Getenv("GO_M_CAS_HELPER_RUN")
	gate := os.Getenv("GO_M_CAS_HELPER_GATE")
	for {
		_, statErr := os.Stat(gate)
		if statErr == nil {
			break
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			os.Exit(11)
		}
		time.Sleep(time.Millisecond)
	}
	store, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil {
		os.Exit(11)
	}
	snapshot, _, err := store.LoadVersioned(runID)
	if err != nil {
		os.Exit(11)
	}
	if _, err := store.SaveIfRevision(snapshot, 1); err != nil {
		if errors.Is(err, ErrTableIncrementalExecutionSnapshotConflict) {
			os.Exit(10)
		}
		os.Exit(11)
	}
	os.Exit(0)
}

func TestIncrementalExecutionFileStoreInspectRejectsCorruptLockMetadata(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runID := "corrupt-lock-metadata"
	if err := os.MkdirAll(store.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.snapshotPath(runID)+".lock", []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InspectRunLock(runID); err == nil || !strings.Contains(err.Error(), "decode execution lock metadata") {
		t.Fatalf("InspectRunLock error = %v; want metadata decode error", err)
	}
}

func TestIncrementalExecutionFileStoreRejectsInvalidLockMetadataFields(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	valid := TableIncrementalExecutionFileLockInfo{
		Version:   1,
		LockID:    "0123456789abcdef0123456789abcdef",
		PID:       123,
		Hostname:  "worker-1",
		CreatedAt: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC),
	}
	tests := []struct {
		name   string
		mutate func(*TableIncrementalExecutionFileLockInfo)
	}{
		{name: "unsupported version", mutate: func(v *TableIncrementalExecutionFileLockInfo) { v.Version = 2 }},
		{name: "short lock ID", mutate: func(v *TableIncrementalExecutionFileLockInfo) { v.LockID = "abcd" }},
		{name: "non-hex lock ID", mutate: func(v *TableIncrementalExecutionFileLockInfo) { v.LockID = "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz" }},
		{name: "zero process ID", mutate: func(v *TableIncrementalExecutionFileLockInfo) { v.PID = 0 }},
		{name: "unnormalized hostname", mutate: func(v *TableIncrementalExecutionFileLockInfo) { v.Hostname = " worker-1 " }},
		{name: "missing creation time", mutate: func(v *TableIncrementalExecutionFileLockInfo) { v.CreatedAt = time.Time{} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info := valid
			test.mutate(&info)
			data, err := json.Marshal(info)
			if err != nil {
				t.Fatal(err)
			}
			runID := "invalid-lock-" + strings.ReplaceAll(test.name, " ", "-")
			lockPath := store.snapshotPath(runID) + ".lock"
			if err := os.WriteFile(lockPath, data, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := store.InspectRunLock(runID); err == nil {
				t.Fatal("InspectRunLock accepted invalid metadata")
			}
			after, err := os.ReadFile(lockPath)
			if err != nil {
				t.Fatalf("invalid lock was unexpectedly removed: %v", err)
			}
			if string(after) != string(data) {
				t.Fatal("invalid lock metadata was modified")
			}
		})
	}
}

func TestIncrementalExecutionFileStoreRejectsTrailingAndUnknownLockMetadata(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runID := "trailing-lock-metadata"
	lockPath := store.snapshotPath(runID) + ".lock"
	valid := []byte(`{"version":1,"lockId":"0123456789abcdef0123456789abcdef","pid":123,"createdAt":"2026-12-06T00:00:00Z"}`)
	for _, test := range []struct {
		name string
		data []byte
	}{
		{name: "second JSON value", data: append(append([]byte(nil), valid...), []byte(` {}`)...)},
		{name: "unknown field", data: []byte(`{"version":1,"lockId":"0123456789abcdef0123456789abcdef","pid":123,"createdAt":"2026-12-06T00:00:00Z","owner":"unexpected"}`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(lockPath, test.data, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := store.InspectRunLock(runID); err == nil || !strings.Contains(err.Error(), "decode execution lock metadata") {
				t.Fatalf("InspectRunLock error = %v; want strict decoding error", err)
			}
		})
	}
}

func TestIncrementalExecutionFileStoreUnlockPreservesReplacementLock(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const runID = "replacement-lock"
	unlock, err := store.acquireRunLock(runID)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := store.snapshotPath(runID) + ".lock"
	originalPath := lockPath + ".original"
	if err := os.Rename(lockPath, originalPath); err != nil {
		t.Fatal(err)
	}
	replacement := []byte("replacement lock owner")
	if err := os.WriteFile(lockPath, replacement, 0o600); err != nil {
		t.Fatal(err)
	}

	unlock()

	got, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("replacement lock was removed during unlock: %v", err)
	}
	if string(got) != string(replacement) {
		t.Fatalf("replacement lock contents = %q, want %q", got, replacement)
	}
	if _, err := os.Stat(originalPath); err != nil {
		t.Fatalf("original lock file was modified or removed: %v", err)
	}
}
