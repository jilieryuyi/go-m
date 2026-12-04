package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestIncrementalExecutionFileStoreRoundTripAndDetachedLoad(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "checkpoints")
	store, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil { t.Fatal(err) }
	run, err := NewTableIncrementalExecutionRun("file-store/../run-1", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	if _, ok, err := run.ClaimReadyTask(); err != nil || !ok { t.Fatal("expected ready task") }
	if err := run.CompleteTask("source", nil); err != nil { t.Fatal(err) }
	want := run.Snapshot()
	if err := store.Save(want); err != nil { t.Fatal(err) }
	got, err := store.Load(want.RunID)
	if err != nil { t.Fatal(err) }
	if got.RunID != want.RunID || got.ScheduleFingerprint != want.ScheduleFingerprint || len(got.Tasks) != len(want.Tasks) {
		t.Fatalf("loaded snapshot differs: got %#v want %#v", got, want)
	}
	restored, err := RestoreTableIncrementalExecutionRun(got, incrementalTestSchedule(), TableIncrementalExecutionRecoveryOptions{})
	if err != nil { t.Fatal(err) }
	next, ok, err := restored.ClaimReadyTask()
	if err != nil || !ok || next.PlanNodeID != "left" {
		t.Fatalf("restored file-backed run claim = %#v, %v, %v", next, ok, err)
	}
	got.Tasks[0].PlanNodeID = "mutated"
	again, err := store.Load(want.RunID)
	if err != nil { t.Fatal(err) }
	if again.Tasks[0].PlanNodeID == "mutated" { t.Fatal("load returned mutable store-owned data") }
}

func TestIncrementalExecutionFileStoreRejectsCorruptionAndUnknownVersion(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	run, err := NewTableIncrementalExecutionRun("corrupt-me", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	snapshot := run.Snapshot()
	if err := store.Save(snapshot); err != nil { t.Fatal(err) }
	path := store.snapshotPath(snapshot.RunID)
	if err := os.WriteFile(path, []byte(`{"version":99,"payload":{},"checksum":"bad"}`), 0o600); err != nil { t.Fatal(err) }
	_, err = store.Load(snapshot.RunID)
	if err == nil || !strings.Contains(err.Error(), "unsupported execution snapshot file version") {
		t.Fatalf("load error = %v, want unsupported version", err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"payload":{"runId":"corrupt-me"},"checksum":"bad"}`), 0o600); err != nil { t.Fatal(err) }
	_, err = store.Load(snapshot.RunID)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") { t.Fatalf("load error = %v, want checksum mismatch", err) }
}

func TestIncrementalExecutionFileStoreRejectsInvalidSnapshot(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	err = store.Save(TableIncrementalExecutionRunSnapshot{RunID:"invalid", State:TableIncrementalRunSucceeded})
	if err == nil || !strings.Contains(err.Error(), "invalid execution snapshot") {
		t.Fatalf("save error = %v, want invalid snapshot", err)
	}
	if _, err := store.Load("missing"); err == nil { t.Fatal("expected missing snapshot error") }
	if _, err := NewTableIncrementalExecutionFileStore(""); err == nil { t.Fatal("expected empty directory error") }
}

func TestIncrementalExecutionFileStoreRevisionCompareAndSwap(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	run, err := NewTableIncrementalExecutionRun("revision-run", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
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
	if err != nil { t.Fatal(err) }
	run, err := NewTableIncrementalExecutionRun("concurrent-revision", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	snapshot := run.Snapshot()
	if _, err := store.SaveIfRevision(snapshot, 0); err != nil { t.Fatal(err) }

	const writers = 12
	var wg sync.WaitGroup
	successes := make(chan uint64, writers)
	conflicts := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			revision, err := store.SaveIfRevision(snapshot, 1)
			if err != nil { conflicts <- err; return }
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
		if revision != 2 { t.Fatalf("winning revision = %d, want 2", revision) }
	}
	for err := range conflicts {
		if !strings.Contains(err.Error(), "revision conflict") { t.Fatalf("unexpected writer error: %v", err) }
	}
}

func TestIncrementalExecutionFileStoreCoordinatesIndependentInstances(t *testing.T) {
	directory := t.TempDir()
	seed, err := NewTableIncrementalExecutionFileStore(directory)
	if err != nil { t.Fatal(err) }
	run, err := NewTableIncrementalExecutionRun("cross-instance", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	snapshot := run.Snapshot()
	if _, err := seed.SaveIfRevision(snapshot, 0); err != nil { t.Fatal(err) }

	const writers = 8
	var wg sync.WaitGroup
	successes := make(chan uint64, writers)
	conflicts := make(chan error, writers)
	for i := 0; i < writers; i++ {
		store, err := NewTableIncrementalExecutionFileStore(directory)
		if err != nil { t.Fatal(err) }
		wg.Add(1)
		go func(store *TableIncrementalExecutionFileStore) {
			defer wg.Done()
			revision, err := store.SaveIfRevision(snapshot, 1)
			if err != nil { conflicts <- err; return }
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
		if revision != 2 { t.Fatalf("winning revision = %d, want 2", revision) }
	}
	for err := range conflicts {
		if !strings.Contains(err.Error(), "revision conflict") { t.Fatalf("unexpected writer error: %v", err) }
	}
}
