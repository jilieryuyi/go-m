package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestJoinOrderAccuracyTrackerExportRestore(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "run-1", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}

	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := RestoreJoinOrderAccuracyTracker(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tracker.Snapshot(), restored.Snapshot()) {
		t.Fatal("restored tracker summaries differ from source")
	}
	if err := restored.Observe(planID, relations, predicates, plan, feedback); err == nil {
		t.Fatal("restored execution IDs must remain deduplicated")
	}
	snapshot.StageOrder[0] = "mutated"
	original, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(snapshot.StageOrder, original.StageOrder) {
		t.Fatal("exported snapshot must not alias tracker state")
	}
}

func TestFileJoinOrderAccuracyStoreRoundTrip(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(5)
	if err != nil {
		t.Fatal(err)
	}
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "persisted-run", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}

	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "nested", "accuracy.json")}
	if err := SaveJoinOrderAccuracyTracker(store, tracker); err != nil {
		t.Fatal(err)
	}
	restored, err := LoadJoinOrderAccuracyTracker(store)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tracker.Snapshot(), restored.Snapshot()) {
		t.Fatal("file-restored tracker summaries differ")
	}
	if err := restored.Observe(planID, relations, predicates, plan, feedback); err == nil {
		t.Fatal("persisted execution IDs must remain deduplicated")
	}
	info, err := os.Stat(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("snapshot permissions are too broad: %v", info.Mode().Perm())
	}
}

func TestFileJoinOrderAccuracyStoreRejectsMalformedAndTrailingJSON(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	for _, data := range [][]byte{
		[]byte("{"),
		[]byte("{} {}"),
		[]byte(`{"Version":1,"Unexpected":true}`),
	} {
		if err := os.WriteFile(store.Path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(); err == nil {
			t.Fatalf("expected invalid snapshot rejection for %q", data)
		}
	}
}

func TestRestoreJoinOrderAccuracyTrackerRejectsInvalidState(t *testing.T) {
	cases := []JoinOrderAccuracySnapshot{
		{Version: 99, MaxSamples: 2, MaxStageFingerprints: 32},
		{Version: 1, MaxSamples: 2, MaxStageFingerprints: 31},
		{Version: 1, MaxSamples: 2, MaxStageFingerprints: 32, StageSamples: map[string][]uint64{"x": {1}}},
	}
	for i, candidate := range cases {
		if _, err := RestoreJoinOrderAccuracyTracker(candidate); err == nil {
			t.Fatalf("invalid snapshot %d was accepted", i)
		}
	}
}

func TestJoinOrderAccuracyStoreRejectsNilInputs(t *testing.T) {
	if err := SaveJoinOrderAccuracyTracker(nil, nil); err == nil {
		t.Fatal("nil store must fail")
	}
	if _, err := LoadJoinOrderAccuracyTracker(nil); err == nil {
		t.Fatal("nil store must fail")
	}
	var tracker *JoinOrderAccuracyTracker
	if err := SaveJoinOrderAccuracyTracker(&FileJoinOrderAccuracyStore{Path: "unused"}, tracker); err == nil {
		t.Fatal("nil tracker must fail")
	}
}

func TestJoinOrderAccuracyTrackerConcurrentObserveAndSnapshot(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(128)
	if err != nil {
		t.Fatal(err)
	}
	const executions = 64
	var workers sync.WaitGroup
	errors := make(chan error, executions)
	for i := 0; i < executions; i++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			id := fmt.Sprintf("concurrent-%d", index)
			feedback, err := NewJoinExecutionFeedbackForExecution(planID, id, plan.EstimatedRowsAfterStep)
			if err != nil {
				errors <- err
				return
			}
			errors <- tracker.Observe(planID, relations, predicates, plan, feedback)
			_ = tracker.Snapshot()
		}(i)
	}
	workers.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, accuracy := range tracker.Snapshot() {
		if accuracy.SampleCount != executions {
			t.Fatalf("concurrent sample count=%d, want %d", accuracy.SampleCount, executions)
		}
	}
}
