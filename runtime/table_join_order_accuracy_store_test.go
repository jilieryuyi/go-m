package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)


func marshalSealedJoinAccuracySnapshotForTest(t *testing.T, snapshot JoinOrderAccuracySnapshot) []byte {
	t.Helper()
	digest, err := joinAccuracySnapshotDigest(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.IntegritySHA256 = digest
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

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
	if hostEnforcesPosixFileModes() && info.Mode().Perm()&0077 != 0 {
		t.Fatalf("snapshot permissions are too broad: %v", info.Mode().Perm())
	}
}


func TestFileJoinOrderAccuracyStoreRejectsSymlinkSnapshotSlots(t *testing.T) {
	dir := t.TempDir()
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(dir, "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "external.json")
	if err := os.WriteFile(target, marshalSealedJoinAccuracySnapshotForTest(t, snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, store.Path); err != nil {
		t.Skipf("symlinks unavailable on this platform: %v", err)
	}
	if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("symlink snapshot must be rejected without following it, got %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("external target should remain untouched: %v", err)
	}
}


func TestFileJoinOrderAccuracyStoreLoadRejectsUnsafeSlotEvenWithValidPeer(t *testing.T) {
	for _, unsafeSlot := range []string{"primary", "previous"} {
		t.Run(unsafeSlot, func(t *testing.T) {
			dir := t.TempDir()
			store := &FileJoinOrderAccuracyStore{Path: filepath.Join(dir, "accuracy.json")}
			tracker, err := NewJoinOrderAccuracyTracker(3)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := tracker.Export()
			if err != nil {
				t.Fatal(err)
			}
			valid := marshalSealedJoinAccuracySnapshotForTest(t, snapshot)
			external := filepath.Join(dir, "external.json")
			if err := os.WriteFile(external, valid, 0600); err != nil {
				t.Fatal(err)
			}
			if unsafeSlot == "primary" {
				if err := os.Symlink(external, store.Path); err != nil {
					t.Skipf("symlinks unavailable on this platform: %v", err)
				}
				if err := os.WriteFile(store.Path+".previous", valid, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.WriteFile(store.Path, valid, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(external, store.Path+".previous"); err != nil {
					t.Skipf("symlinks unavailable on this platform: %v", err)
				}
			}
			if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), "unsafe "+unsafeSlot) {
				t.Fatalf("Load must reject unsafe %s slot instead of silently selecting its valid peer, got %v", unsafeSlot, err)
			}
			if _, err := os.Stat(external); err != nil {
				t.Fatalf("external symlink target should remain untouched: %v", err)
			}
		})
	}
}

func TestReadJoinAccuracySnapshotRejectsDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := readJoinAccuracySnapshotFile(path); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("directory snapshot slot must be rejected explicitly, got %v", err)
	}
}


func TestFileJoinOrderAccuracyStoreSavePreservesUnsafeSlotAndBackup(t *testing.T) {
	dir := t.TempDir()
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(dir, "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	backup := marshalSealedJoinAccuracySnapshotForTest(t, snapshot)
	if err := os.Mkdir(store.Path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", backup, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err == nil || !strings.Contains(err.Error(), "unsafe primary") {
		t.Fatalf("Save must reject unsafe primary slot, got %v", err)
	}
	info, err := os.Stat(store.Path)
	if err != nil || !info.IsDir() {
		t.Fatalf("unsafe primary directory was changed: info=%v err=%v", info, err)
	}
	backupAfter, err := os.ReadFile(store.Path + ".previous")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(backupAfter, backup) {
		t.Fatal("valid previous snapshot changed after unsafe primary rejection")
	}
}

func TestFileJoinOrderAccuracyStoreSaveRefusesWhenBothSlotsAreCorrupt(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	primary := []byte("{broken-primary")
	previous := []byte("{broken-previous")
	if err := os.WriteFile(store.Path, primary, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", previous, 0600); err != nil {
		t.Fatal(err)
	}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err == nil || !strings.Contains(err.Error(), "both slots are unusable") {
		t.Fatalf("Save must refuse to erase two corrupt evidence files, got %v", err)
	}
	primaryAfter, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	previousAfter, err := os.ReadFile(store.Path + ".previous")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(primaryAfter, primary) || !bytes.Equal(previousAfter, previous) {
		t.Fatal("corrupt evidence changed despite fail-closed Save")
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
		{
			Version: CurrentJoinOrderAccuracySnapshotVersion, MaxSamples: 2, MaxStageFingerprints: 32,
			StageSamples: map[string][]uint64{"x": {1}}, StageOrder: []string{"x"},
		},
		{
			Version: CurrentJoinOrderAccuracySnapshotVersion, MaxSamples: 2, MaxStageFingerprints: 32,
			ExecutionOrder: []string{"execution-without-stage", "execution-without-stage"},
		},
	}
	for i, candidate := range cases {
		if _, err := RestoreJoinOrderAccuracyTracker(candidate); err == nil {
			t.Fatalf("invalid snapshot %d was accepted", i)
		}
	}
}

// Stage histories may be pruned while execution IDs remain retained for
// deduplication, so an execution-only snapshot is a legitimate state rather
// than an impossible one.
func TestRestoreJoinOrderAccuracyTrackerAcceptsFullyPrunedStageHistory(t *testing.T) {
	snapshot := JoinOrderAccuracySnapshot{
		Version: CurrentJoinOrderAccuracySnapshotVersion, MaxSamples: 2, MaxStageFingerprints: 32,
		ExecutionOrder: []string{"execution-without-stage"},
	}
	tracker, err := RestoreJoinOrderAccuracyTracker(snapshot)
	if err != nil {
		t.Fatalf("execution-only snapshot must restore: %v", err)
	}
	if _, retained := tracker.executionIDs["execution-without-stage"]; !retained {
		t.Fatal("restored tracker lost the retained execution ID")
	}
	if len(tracker.stageOrder) != 0 {
		t.Fatalf("restored tracker invented stage history: %v", tracker.stageOrder)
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

func TestJoinOrderAccuracyTrackerObserveStatsUsesExecutionPlanMapping(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(4)
	if err != nil {
		t.Fatal(err)
	}
	nodeIDs := make([]string, len(plan.EstimatedRowsAfterStep))
	nodes := make(map[string]TableOperatorStats, len(nodeIDs))
	operations := make(map[string]string, len(nodeIDs))
	for i, rows := range plan.EstimatedRowsAfterStep {
		id := fmt.Sprintf("join-stage-%d", i)
		nodeIDs[i] = id
		nodes[id] = TableOperatorStats{RowsOut: rows * 2, RowsOutObserved: true}
		operations[id] = "Join"
	}
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "stats-execution-1",
		JoinOrderPlanFingerprint: planID,
		JoinOrderRelationOrder: append([]int(nil), plan.RelationOrder...),
		JoinOrderJoinNodeIDsInExecutionOrder: nodeIDs,
		Closed: true,
		Completed: true,
		Nodes: nodes,
		NodeOperations: operations,
	}
	observedAt := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	if err := tracker.ObserveStats(planID, relations, predicates, plan, snapshot, observedAt); err != nil {
		t.Fatal(err)
	}
	for _, accuracy := range tracker.Snapshot() {
		if accuracy.SampleCount != 1 || accuracy.MeanAbsoluteErrorPercent != 50 {
			t.Fatalf("unexpected stats-derived accuracy: %+v", accuracy)
		}
	}
	if err := tracker.ObserveStats(planID, relations, predicates, plan, snapshot, observedAt); err == nil {
		t.Fatal("repeated execution snapshot must be rejected")
	}
}

func TestJoinOrderAccuracyTrackerObserveStatsRejectsPlanOrderMismatch(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(2)
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "wrong-order",
		JoinOrderPlanFingerprint: planID,
		JoinOrderRelationOrder: []int{999},
		JoinOrderJoinNodeIDsInExecutionOrder: []string{"join-0"},
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{"join-0": {RowsOut: 1, RowsOutObserved: true}},
		NodeOperations: map[string]string{"join-0": "Join"},
	}
	if err := tracker.ObserveStats(planID, relations, predicates, plan, snapshot, time.Now()); err == nil {
		t.Fatal("snapshot with a different optimizer relation order must be rejected")
	}
	if len(tracker.Snapshot()) != 0 {
		t.Fatal("rejected snapshot must not mutate tracker")
	}
}

func TestJoinOrderAccuracyTrackerObserveStatsRequiresObservationTime(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(2)
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "missing-time",
		JoinOrderPlanFingerprint: planID,
		JoinOrderRelationOrder: append([]int(nil), plan.RelationOrder...),
		JoinOrderJoinNodeIDsInExecutionOrder: make([]string, len(plan.EstimatedRowsAfterStep)),
		Closed: true,
		Completed: true,
		Nodes: make(map[string]TableOperatorStats, len(plan.EstimatedRowsAfterStep)),
		NodeOperations: make(map[string]string, len(plan.EstimatedRowsAfterStep)),
	}
	for i := range snapshot.JoinOrderJoinNodeIDsInExecutionOrder {
		id := fmt.Sprintf("join-%d", i)
		snapshot.JoinOrderJoinNodeIDsInExecutionOrder[i] = id
		snapshot.Nodes[id] = TableOperatorStats{RowsOutObserved: true}
		snapshot.NodeOperations[id] = "Join"
	}
	if err := tracker.ObserveStats(planID, relations, predicates, plan, snapshot, time.Time{}); err == nil {
		t.Fatal("zero observation time must be rejected")
	}
}

func TestJoinOrderAccuracyTrackerObserveStatsRejectsPlanFingerprintMismatch(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(2)
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "wrong-plan",
		JoinOrderPlanFingerprint: "another-plan",
		JoinOrderRelationOrder: append([]int(nil), plan.RelationOrder...),
		JoinOrderJoinNodeIDsInExecutionOrder: make([]string, len(plan.EstimatedRowsAfterStep)),
		Closed: true,
		Completed: true,
		Nodes: make(map[string]TableOperatorStats, len(plan.EstimatedRowsAfterStep)),
		NodeOperations: make(map[string]string, len(plan.EstimatedRowsAfterStep)),
	}
	for i := range snapshot.JoinOrderJoinNodeIDsInExecutionOrder {
		id := fmt.Sprintf("join-%d", i)
		snapshot.JoinOrderJoinNodeIDsInExecutionOrder[i] = id
		snapshot.Nodes[id] = TableOperatorStats{RowsOutObserved: true}
		snapshot.NodeOperations[id] = "Join"
	}
	if err := tracker.ObserveStats(planID, relations, predicates, plan, snapshot, time.Now()); err == nil {
		t.Fatal("snapshot with a different Join plan fingerprint must be rejected")
	}
}

type testJoinAccuracyStore struct {
	snapshot JoinOrderAccuracySnapshot
	hasSnapshot bool
	saveErr error
}

func (store *testJoinAccuracyStore) Load() (JoinOrderAccuracySnapshot, error) {
	if !store.hasSnapshot {
		return JoinOrderAccuracySnapshot{}, ErrJoinOrderAccuracySnapshotNotFound
	}
	return store.snapshot, nil
}

func (store *testJoinAccuracyStore) Save(snapshot JoinOrderAccuracySnapshot) error {
	if store.saveErr != nil {
		return store.saveErr
	}
	store.snapshot = snapshot
	store.hasSnapshot = true
	return nil
}

func TestPersistentJoinAccuracyTrackerAutosavesAndRestores(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	store := &testJoinAccuracyStore{}
	persistent, err := OpenPersistentJoinOrderAccuracyTracker(store, 8, 2)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("autosave-%d", i)
		feedback, _ := NewJoinExecutionFeedbackForExecution(planID, id, plan.EstimatedRowsAfterStep)
		if err := persistent.Observe(planID, relations, predicates, plan, feedback); err != nil {
			t.Fatal(err)
		}
	}
	if !store.hasSnapshot {
		t.Fatal("tracker did not save at configured observation interval")
	}
	if got := persistent.PendingObservations(); got != 0 {
		t.Fatalf("pending observations after save=%d, want 0", got)
	}
	restored, err := OpenPersistentJoinOrderAccuracyTracker(store, 8, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(persistent.Snapshot(), restored.Snapshot()) {
		t.Fatal("reopened persistent tracker differs from saved state")
	}
	duplicate, _ := NewJoinExecutionFeedbackForExecution(planID, "autosave-0", plan.EstimatedRowsAfterStep)
	if err := restored.Observe(planID, relations, predicates, plan, duplicate); err == nil {
		t.Fatal("reopened tracker must preserve execution-ID deduplication")
	}
	if err := restored.Close(); err != nil {
		t.Fatal(err)
	}
	if err := restored.Observe(planID, relations, predicates, plan, duplicate); err == nil {
		t.Fatal("closed tracker must reject new observations")
	}
}

func TestPersistentJoinAccuracyTrackerRetriesFailedSave(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	store := &testJoinAccuracyStore{saveErr: fmt.Errorf("simulated disk failure")}
	persistent, err := OpenPersistentJoinOrderAccuracyTracker(store, 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "retry-save", plan.EstimatedRowsAfterStep)
	if err := persistent.Observe(planID, relations, predicates, plan, feedback); err == nil {
		t.Fatal("save failure must be returned")
	}
	if got := persistent.PendingObservations(); got != 1 {
		t.Fatalf("failed save must retain dirty state, got %d pending", got)
	}
	if len(persistent.Snapshot()) == 0 {
		t.Fatal("failed persistence must not roll back the accepted in-memory observation")
	}
	store.saveErr = nil
	if err := persistent.Flush(); err != nil {
		t.Fatal(err)
	}
	if !store.hasSnapshot || persistent.PendingObservations() != 0 {
		t.Fatal("retry did not persist and clear dirty state")
	}
}

func TestPersistentJoinAccuracyTrackerFlushesOnClose(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	store := &testJoinAccuracyStore{}
	persistent, err := OpenPersistentJoinOrderAccuracyTracker(store, 4, 10)
	if err != nil {
		t.Fatal(err)
	}
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "close-flush", plan.EstimatedRowsAfterStep)
	if err := persistent.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}
	if store.hasSnapshot {
		t.Fatal("tracker should not save before interval or explicit close")
	}
	if err := persistent.Close(); err != nil {
		t.Fatal(err)
	}
	if !store.hasSnapshot {
		t.Fatal("close did not flush pending observations")
	}
	if err := persistent.Close(); err != nil {
		t.Fatalf("close should be idempotent: %v", err)
	}
}

func TestPersistentJoinAccuracyTrackerRejectsCorruptExistingStore(t *testing.T) {
	store := &testJoinAccuracyStore{
		hasSnapshot: true,
		snapshot: JoinOrderAccuracySnapshot{Version: 99},
	}
	if _, err := OpenPersistentJoinOrderAccuracyTracker(store, 4, 1); err == nil {
		t.Fatal("corrupt existing snapshot must not be treated as first startup")
	}
}

func TestPersistentJoinAccuracyTrackerConcurrentObservations(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	store := &testJoinAccuracyStore{}
	persistent, err := OpenPersistentJoinOrderAccuracyTracker(store, 64, 8)
	if err != nil {
		t.Fatal(err)
	}
	const executions = 32
	var workers sync.WaitGroup
	errs := make(chan error, executions)
	for i := 0; i < executions; i++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			id := fmt.Sprintf("persistent-concurrent-%d", index)
			feedback, _ := NewJoinExecutionFeedbackForExecution(planID, id, plan.EstimatedRowsAfterStep)
			errs <- persistent.Observe(planID, relations, predicates, plan, feedback)
		}(i)
	}
	workers.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, accuracy := range persistent.Snapshot() {
		if accuracy.SampleCount != executions {
			t.Fatalf("concurrent persistent sample count=%d, want %d", accuracy.SampleCount, executions)
		}
	}
	if err := persistent.Close(); err != nil {
		t.Fatal(err)
	}
	if !store.hasSnapshot {
		t.Fatal("concurrent observations were not flushed on close")
	}
}



type testLifecycleJoinAccuracyStore struct {
	testJoinAccuracyStore
	releaseCalls int
	saveCalls int
	releaseFailures int
	loadErr error
}

func (store *testLifecycleJoinAccuracyStore) Load() (JoinOrderAccuracySnapshot, error) {
	if store.loadErr != nil {
		return JoinOrderAccuracySnapshot{}, store.loadErr
	}
	return store.testJoinAccuracyStore.Load()
}

func (store *testLifecycleJoinAccuracyStore) Save(snapshot JoinOrderAccuracySnapshot) error {
	store.saveCalls++
	return store.testJoinAccuracyStore.Save(snapshot)
}

func (store *testLifecycleJoinAccuracyStore) AcquireLifecycleLock() (func() error, error) {
	return func() error {
		store.releaseCalls++
		if store.releaseFailures > 0 {
			store.releaseFailures--
			return fmt.Errorf("simulated lifecycle lock release failure")
		}
		return nil
	}, nil
}

func TestPersistentJoinAccuracyTrackerCloseRetriesFlushAndLockRelease(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	store := &testLifecycleJoinAccuracyStore{
		releaseFailures: 1,
	}
	persistent, err := OpenPersistentJoinOrderAccuracyTracker(store, 4, 10)
	if err != nil {
		t.Fatal(err)
	}
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "close-retry", plan.EstimatedRowsAfterStep)
	if err := persistent.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}

	store.saveErr = fmt.Errorf("simulated close flush failure")
	if err := persistent.Close(); err == nil {
		t.Fatal("close must report a failed final flush")
	}
	if got := persistent.PendingObservations(); got != 1 {
		t.Fatalf("failed close flush lost pending observations: got %d", got)
	}
	if store.releaseCalls != 0 {
		t.Fatalf("lifecycle lock released before successful flush: calls=%d", store.releaseCalls)
	}
	if err := persistent.Observe(planID, relations, predicates, plan, JoinExecutionFeedback{}); err == nil {
		t.Fatal("invalid observation should fail while tracker remains open")
	}

	store.saveErr = nil
	if err := persistent.Close(); err == nil || !strings.Contains(err.Error(), "release Join accuracy lifecycle lock") {
		t.Fatalf("first successful flush should surface injected release failure, got %v", err)
	}
	if got := persistent.PendingObservations(); got != 0 {
		t.Fatalf("successful flush did not clear pending observations: got %d", got)
	}
	if store.releaseCalls != 1 {
		t.Fatalf("expected one release attempt, got %d", store.releaseCalls)
	}

	// A failed release must leave Close retryable and must not discard the
	// release callback. The next Close retries only release, not Save.
	savesBeforeRetry := store.saveCalls
	if err := persistent.Close(); err != nil {
		t.Fatalf("close retry should release lock: %v", err)
	}
	if store.releaseCalls != 2 {
		t.Fatalf("expected release retry, calls=%d", store.releaseCalls)
	}
	if err := persistent.Close(); err != nil {
		t.Fatalf("closed tracker Close should be idempotent: %v", err)
	}
	if store.releaseCalls != 2 {
		t.Fatalf("idempotent Close repeated release: calls=%d", store.releaseCalls)
	}
	if savesBeforeRetry != 2 || store.saveCalls != savesBeforeRetry {
		t.Fatalf("release retry should not repeat successful flush (one failed flush and one successful flush already ran): saves before=%d after=%d", savesBeforeRetry, store.saveCalls)
	}
}

func TestPersistentJoinAccuracyTrackerReleasesLifecycleLockAfterLoadFailure(t *testing.T) {
	loadFailure := fmt.Errorf("simulated snapshot read failure")
	store := &testLifecycleJoinAccuracyStore{loadErr: loadFailure}
	if _, err := OpenPersistentJoinOrderAccuracyTracker(store, 4, 2); !errors.Is(err, loadFailure) {
		t.Fatalf("open should preserve the load error, got %v", err)
	}
	if store.releaseCalls != 1 {
		t.Fatalf("open failure did not release acquired lifecycle lock exactly once: calls=%d", store.releaseCalls)
	}
}

func TestFileJoinOrderAccuracyStoreRecoversPreviousValidSnapshot(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(4)
	if err != nil {
		t.Fatal(err)
	}
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	first, _ := NewJoinExecutionFeedbackForExecution(planID, "generation-1", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, first); err != nil {
		t.Fatal(err)
	}
	if err := SaveJoinOrderAccuracyTracker(store, tracker); err != nil {
		t.Fatal(err)
	}
	second, _ := NewJoinExecutionFeedbackForExecution(planID, "generation-2", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, second); err != nil {
		t.Fatal(err)
	}
	if err := SaveJoinOrderAccuracyTracker(store, tracker); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	recovered, err := LoadJoinOrderAccuracyTracker(store)
	if err != nil {
		t.Fatalf("load should fall back to previous valid generation: %v", err)
	}
	snapshot, err := recovered.Export()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.ExecutionOrder) != 1 || snapshot.ExecutionOrder[0] != "generation-1" {
		t.Fatalf("recovery returned wrong generation: %v", snapshot.ExecutionOrder)
	}
}

func TestFileJoinOrderAccuracyStoreLoadsPreviousWhenPrimaryMissing(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(4)
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "backup-only", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	data := marshalSealedJoinAccuracySnapshotForTest(t, snapshot)
	if err := os.MkdirAll(filepath.Dir(store.Path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadJoinOrderAccuracyTracker(store)
	if err != nil {
		t.Fatalf("load should recover from previous generation: %v", err)
	}
	if !reflect.DeepEqual(tracker.Snapshot(), loaded.Snapshot()) {
		t.Fatal("previous-generation restore differs from expected tracker")
	}
}

func TestFileJoinOrderAccuracyStoreDoesNotReplaceBackupWithCorruptPrimary(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(4)
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	first, _ := NewJoinExecutionFeedbackForExecution(planID, "known-good", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, first); err != nil {
		t.Fatal(err)
	}
	if err := SaveJoinOrderAccuracyTracker(store, tracker); err != nil {
		t.Fatal(err)
	}
	second, _ := NewJoinExecutionFeedbackForExecution(planID, "new-generation", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, second); err != nil {
		t.Fatal(err)
	}
	if err := SaveJoinOrderAccuracyTracker(store, tracker); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	// The generation-1 snapshot only ever lived in the primary slot, so
	// corrupting that slot genuinely loses it. The invariant under test is
	// narrower: the surviving backup must not be replaced by the save that
	// recovered from the corrupt primary.
	backupBefore, err := os.ReadFile(store.Path + ".previous")
	if err != nil {
		t.Fatalf("known-good backup was lost before recovery: %v", err)
	}
	third, _ := NewJoinExecutionFeedbackForExecution(planID, "third-generation", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, third); err != nil {
		t.Fatal(err)
	}
	if err := SaveJoinOrderAccuracyTracker(store, tracker); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadJoinOrderAccuracyTracker(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loaded.Export(); err != nil {
		t.Fatal(err)
	}
	backup, err := readJoinAccuracySnapshotFile(store.Path + ".previous")
	if err != nil {
		t.Fatalf("known-good backup was lost: %v", err)
	}
	backupAfter, err := os.ReadFile(store.Path + ".previous")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(backupBefore, backupAfter) {
		t.Fatalf("recovering from a corrupt primary rewrote the backup: %s", backupAfter)
	}
	if len(backup.ExecutionOrder) != 1 || backup.ExecutionOrder[0] != "known-good" {
		t.Fatalf("backup generation unexpectedly changed: %v", backup.ExecutionOrder)
	}
}


func TestFileJoinOrderAccuracyStoreRejectsFuturePrimaryWithoutFallback(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	current, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	future := current
	future.Version = CurrentJoinOrderAccuracySnapshotVersion + 1
	data, err := json.Marshal(future)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, data, 0600); err != nil {
		t.Fatal(err)
	}
	backup := marshalSealedJoinAccuracySnapshotForTest(t, current)
	if err := os.WriteFile(store.Path+".previous", backup, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		t.Fatalf("future primary must be rejected without backup fallback, got %v", err)
	}
}

func TestFileJoinOrderAccuracyStoreRefusesDowngradeOverwrite(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	current, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	future := current
	future.Version = CurrentJoinOrderAccuracySnapshotVersion + 1
	futureData, err := json.Marshal(future)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, futureData, 0600); err != nil {
		t.Fatal(err)
	}
	oldData := append([]byte(nil), futureData...)
	if err := store.Save(current); !errors.Is(err, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		t.Fatalf("older runtime must not overwrite future schema, got %v", err)
	}
	after, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, oldData) {
		t.Fatal("future primary changed after rejected downgrade save")
	}
}

func TestRestoreJoinOrderAccuracyTrackerReportsUnsupportedVersion(t *testing.T) {
	tracker, err := NewJoinOrderAccuracyTracker(2)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Version = CurrentJoinOrderAccuracySnapshotVersion + 1
	if _, err := RestoreJoinOrderAccuracyTracker(snapshot); !errors.Is(err, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		t.Fatalf("expected typed unsupported-version error, got %v", err)
	}
}


func TestFileJoinOrderAccuracyStoreMigratesLegacyV1AndAdvancesGeneration(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	legacy.Version = 1
	legacyData, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, legacyData, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != CurrentJoinOrderAccuracySnapshotVersion || loaded.Generation != 0 {
		t.Fatalf("legacy migration produced version=%d generation=%d", loaded.Version, loaded.Generation)
	}
	afterRead, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterRead, legacyData) {
		t.Fatal("loading a legacy snapshot must not rewrite the original file")
	}
	loadedAgain, err := store.Load()
	if err != nil || loadedAgain.Generation != 0 || loadedAgain.Version != CurrentJoinOrderAccuracySnapshotVersion {
		t.Fatalf("repeated legacy migration is not stable: snapshot=%+v err=%v", loadedAgain, err)
	}
	afterSecondRead, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterSecondRead, legacyData) {
		t.Fatal("repeated legacy migration changed the source file")
	}
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	first, err := readJoinAccuracySnapshotFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if first.Generation != 1 {
		t.Fatalf("first persisted generation=%d, want 1", first.Generation)
	}
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	second, err := readJoinAccuracySnapshotFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := readJoinAccuracySnapshotFile(store.Path + ".previous")
	if err != nil {
		t.Fatal(err)
	}
	if second.Generation != 2 || previous.Generation != 1 {
		t.Fatalf("generation chain primary=%d previous=%d, want 2 and 1", second.Generation, previous.Generation)
	}
}

func TestFileJoinOrderAccuracyStoreLoadsHighestValidGeneration(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	older := snapshot
	older.Generation = 4
	newer := snapshot
	newer.Generation = 7
	olderData := marshalSealedJoinAccuracySnapshotForTest(t, older)
	newerData := marshalSealedJoinAccuracySnapshotForTest(t, newer)
	if err := os.WriteFile(store.Path, olderData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", newerData, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Generation != 7 {
		t.Fatalf("loaded stale generation %d, want newest valid generation 7", loaded.Generation)
	}
}

func TestFileJoinOrderAccuracyStoreGenerationOverflowIsRejected(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Generation = ^uint64(0)
	data := marshalSealedJoinAccuracySnapshotForTest(t, snapshot)
	if err := os.WriteFile(store.Path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err == nil {
		t.Fatal("generation overflow must be rejected")
	}
	after, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, data) {
		t.Fatal("snapshot changed after generation overflow rejection")
	}
}


func TestFileJoinOrderAccuracyStoreRejectsFuturePreviousWithoutUsingPrimary(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	current, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	future := current
	future.Version = CurrentJoinOrderAccuracySnapshotVersion + 1
	primaryData := marshalSealedJoinAccuracySnapshotForTest(t, current)
	futureData, _ := json.Marshal(future)
	if err := os.WriteFile(store.Path, primaryData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", futureData, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		t.Fatalf("future previous snapshot must fail closed, got %v", err)
	}
	if err := store.Save(current); !errors.Is(err, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		t.Fatalf("save must not overwrite future previous snapshot, got %v", err)
	}
}


func TestFileJoinOrderAccuracyStoreDetectsDigestTampering(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	data := marshalSealedJoinAccuracySnapshotForTest(t, snapshot)
	tampered := bytes.Replace(data, []byte(`"MaxSamples":3`), []byte(`"MaxSamples":4`), 1)
	if bytes.Equal(data, tampered) {
		t.Fatal("test fixture did not contain expected MaxSamples field")
	}
	if err := os.WriteFile(store.Path, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readJoinAccuracySnapshotFile(store.Path); err == nil {
		t.Fatal("tampered snapshot must fail integrity validation")
	}
}

func TestFileJoinOrderAccuracyStoreLoadReportIdentifiesPreviousGeneration(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := store.LoadWithReport()
	if err != nil {
		t.Fatal(err)
	}
	if !result.Report.UsedPrevious || result.Report.Source != store.Path+".previous" {
		t.Fatalf("unexpected recovery source report: %+v", result.Report)
	}
	if result.Report.Generation != 1 || !result.Report.IntegrityVerified {
		t.Fatalf("unexpected recovery generation/integrity report: %+v", result.Report)
	}
}


func TestFileJoinOrderAccuracyStoreRejectsConflictingEqualGenerations(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	first, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	// Diverge in retained history rather than in capacity: an equal generation
	// with different capacities describes a different tracker configuration
	// and is rejected as an invalid snapshot before the conflict is visible.
	second := first
	second.StageOrder = []string{"divergent-stage"}
	second.StageSamples = map[string][]uint64{"divergent-stage": {1}}
	second.ExecutionOrder = []string{"execution-1"}
	firstData := marshalSealedJoinAccuracySnapshotForTest(t, first)
	secondData := marshalSealedJoinAccuracySnapshotForTest(t, second)
	if err := os.WriteFile(store.Path, firstData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", secondData, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadWithReport(); err == nil {
		t.Fatal("divergent snapshots with the same generation must be rejected")
	}
}


func TestFileJoinOrderAccuracyStoreSaveRejectsConflictingEqualGenerationsWithoutMutation(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	first, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	// See TestFileJoinOrderAccuracyStoreRejectsConflictingEqualGenerations:
	// the divergence must survive snapshot validation.
	second := first
	second.StageOrder = []string{"divergent-stage"}
	second.StageSamples = map[string][]uint64{"divergent-stage": {1}}
	second.ExecutionOrder = []string{"execution-1"}
	primaryBefore := marshalSealedJoinAccuracySnapshotForTest(t, first)
	previousBefore := marshalSealedJoinAccuracySnapshotForTest(t, second)
	if err := os.WriteFile(store.Path, primaryBefore, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", previousBefore, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(first); err == nil || !strings.Contains(err.Error(), "conflict at generation") {
		t.Fatalf("Save must reject divergent equal generations, got %v", err)
	}
	primaryAfter, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	previousAfter, err := os.ReadFile(store.Path + ".previous")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(primaryAfter, primaryBefore) || !bytes.Equal(previousAfter, previousBefore) {
		t.Fatal("conflicting snapshots changed despite rejected Save")
	}
}

func TestFileJoinOrderAccuracyStoreLoadReportsNewerPreviousGeneration(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	primary := snapshot
	primary.Generation = 4
	previous := snapshot
	previous.Generation = 9
	if err := os.WriteFile(store.Path, marshalSealedJoinAccuracySnapshotForTest(t, primary), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", marshalSealedJoinAccuracySnapshotForTest(t, previous), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := store.LoadWithReport()
	if err != nil {
		t.Fatal(err)
	}
	if result.Snapshot.Generation != 9 || !result.Report.UsedPrevious || result.Report.Generation != 9 {
		t.Fatalf("newer previous generation was not selected and reported: snapshot=%d report=%+v", result.Snapshot.Generation, result.Report)
	}
	if result.Report.RecoveryReason != "previous-generation-newer" || result.Report.Source != store.Path+".previous" {
		t.Fatalf("unexpected recovery provenance: %+v", result.Report)
	}
}

func TestFileJoinOrderAccuracyStoreRenameFailurePreservesPrevious(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	if err := os.Mkdir(store.Path, 0700); err != nil {
		t.Fatal(err)
	}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Generation = 5
	backup := marshalSealedJoinAccuracySnapshotForTest(t, snapshot)
	if err := os.WriteFile(store.Path+".previous", backup, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err == nil {
		t.Fatal("renaming a temporary file over a directory must fail")
	}
	after, err := os.ReadFile(store.Path + ".previous")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, backup) {
		t.Fatal("failed primary replacement changed the known-good previous snapshot")
	}
}


func TestFileJoinOrderAccuracyStoreMigratesV2AndRetainsGeneration(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	legacy.Version = 2
	legacy.Generation = 9
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != CurrentJoinOrderAccuracySnapshotVersion || loaded.Generation != 9 || loaded.IntegritySHA256 != "" {
		t.Fatalf("unexpected V2 migration result: %+v", loaded)
	}
}


func TestFileJoinOrderAccuracyStoreRotationPreservesHighestGeneration(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	base, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	stale := base
	stale.Generation = 3
	newest := base
	newest.Generation = 8
	staleData := marshalSealedJoinAccuracySnapshotForTest(t, stale)
	newestData := marshalSealedJoinAccuracySnapshotForTest(t, newest)
	if err := os.WriteFile(store.Path, staleData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+".previous", newestData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(base); err != nil {
		t.Fatal(err)
	}
	primary, err := readJoinAccuracySnapshotFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := readJoinAccuracySnapshotFile(store.Path + ".previous")
	if err != nil {
		t.Fatal(err)
	}
	if primary.Generation != 9 || previous.Generation != 8 {
		t.Fatalf("rotation downgraded retained generations: primary=%d previous=%d", primary.Generation, previous.Generation)
	}
}


func TestFileJoinOrderAccuracyStoreRejectsFutureSchemaWithUnknownFields(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Version = CurrentJoinOrderAccuracySnapshotVersion + 1
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	// Inject the unknown field into the top-level object. The encoded snapshot
	// contains nested objects, so the first '}' closes a child; only the last
	// one terminates the document.
	closing := bytes.LastIndexByte(data, '}')
	if closing < 0 || data[len(data)-1] != '}' {
		t.Fatalf("unexpected snapshot encoding: %s", data)
	}
	forwarded := append([]byte(nil), data[:closing]...)
	forwarded = append(forwarded, []byte(`, "FutureSchemaField": true`)...)
	data = append(forwarded, data[closing:]...)
	if err := os.WriteFile(store.Path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		t.Fatalf("future schema with new fields must remain identifiable, got %v", err)
	}
	if err := store.Save(snapshot); !errors.Is(err, ErrUnsupportedJoinOrderAccuracySnapshotVersion) {
		t.Fatalf("save must refuse to overwrite future schema with new fields, got %v", err)
	}
	after, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, data) {
		t.Fatal("future schema bytes changed after rejected downgrade")
	}
}


type faultJoinAccuracyFileOps struct {
	failPhase    string
	renameTarget string
	failRemove   bool
}

type faultJoinAccuracyTempFile struct {
	joinAccuracyAtomicTempFile
	failPhase string
}

func (f faultJoinAccuracyTempFile) Chmod(mode os.FileMode) error {
	if f.failPhase == "chmod" {
		return errors.New("injected chmod failure")
	}
	return f.joinAccuracyAtomicTempFile.Chmod(mode)
}

func (f faultJoinAccuracyTempFile) Write(data []byte) (int, error) {
	if f.failPhase == "write" {
		return 0, errors.New("injected write failure")
	}
	return f.joinAccuracyAtomicTempFile.Write(data)
}

func (f faultJoinAccuracyTempFile) Sync() error {
	if f.failPhase == "file-sync" {
		return errors.New("injected file sync failure")
	}
	return f.joinAccuracyAtomicTempFile.Sync()
}

func (f faultJoinAccuracyTempFile) Close() error {
	err := f.joinAccuracyAtomicTempFile.Close()
	if f.failPhase == "close" {
		return errors.Join(err, errors.New("injected close failure"))
	}
	return err
}

type faultJoinAccuracyDirectory struct {
	joinAccuracyAtomicDirectory
	failSync bool
}

func (d faultJoinAccuracyDirectory) Sync() error {
	if d.failSync {
		return errors.New("injected directory sync failure")
	}
	return d.joinAccuracyAtomicDirectory.Sync()
}

func (f faultJoinAccuracyFileOps) CreateTemp(dir, pattern string) (joinAccuracyAtomicTempFile, error) {
	if f.failPhase == "create" {
		return nil, errors.New("injected create failure")
	}
	file, err := (osJoinAccuracyAtomicFileOps{}).CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	return faultJoinAccuracyTempFile{joinAccuracyAtomicTempFile: file, failPhase: f.failPhase}, nil
}

func (f faultJoinAccuracyFileOps) Rename(oldPath, newPath string) error {
	if f.failPhase == "rename" && (f.renameTarget == "" || f.renameTarget == newPath) {
		return errors.New("injected rename failure")
	}
	return (osJoinAccuracyAtomicFileOps{}).Rename(oldPath, newPath)
}

func (f faultJoinAccuracyFileOps) Remove(path string) error {
	if f.failRemove {
		return errors.New("injected temp cleanup failure")
	}
	return (osJoinAccuracyAtomicFileOps{}).Remove(path)
}

func (f faultJoinAccuracyFileOps) OpenDir(path string) (joinAccuracyAtomicDirectory, error) {
	if f.failPhase == "directory-open" {
		return nil, errors.New("injected directory open failure")
	}
	directory, err := (osJoinAccuracyAtomicFileOps{}).OpenDir(path)
	if err != nil {
		return nil, err
	}
	return faultJoinAccuracyDirectory{joinAccuracyAtomicDirectory: directory, failSync: f.failPhase == "directory-sync"}, nil
}

func TestWriteJoinAccuracySnapshotAtomicallyFailureMatrix(t *testing.T) {
	for _, phase := range []string{"create", "chmod", "write", "file-sync", "close", "rename"} {
		t.Run(phase, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "snapshot.json")
			original := []byte("old-snapshot")
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			err := writeJoinAccuracySnapshotAtomicallyWithOps(path, []byte("new-snapshot"), faultJoinAccuracyFileOps{failPhase: phase})
			if err == nil {
				t.Fatal("injected failure must be returned")
			}
			after, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if !bytes.Equal(after, original) {
				t.Fatalf("destination changed after %s failure: %q", phase, after)
			}
			temps, globErr := filepath.Glob(filepath.Join(dir, ".join-accuracy-*.tmp"))
			if globErr != nil {
				t.Fatal(globErr)
			}
			if len(temps) != 0 {
				t.Fatalf("temporary files leaked after %s failure: %v", phase, temps)
			}
		})
	}
}

func TestWriteJoinAccuracySnapshotAtomicallyReportsCleanupFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snapshot.json")
	original := []byte("old-snapshot")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	err := writeJoinAccuracySnapshotAtomicallyWithOps(path, []byte("new-snapshot"), faultJoinAccuracyFileOps{
		failPhase:  "write",
		failRemove: true,
	})
	if err == nil || !strings.Contains(err.Error(), "injected write failure") || !strings.Contains(err.Error(), "injected temp cleanup failure") {
		t.Fatalf("expected both write and cleanup failures, got %v", err)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(after, original) {
		t.Fatalf("destination changed after failed write: %q", after)
	}
	temps, globErr := filepath.Glob(filepath.Join(dir, ".join-accuracy-*.tmp"))
	if globErr != nil {
		t.Fatal(globErr)
	}
	if len(temps) != 1 {
		t.Fatalf("injected cleanup failure should leave one diagnosable temp file, got %v", temps)
	}
}

func TestWriteJoinAccuracySnapshotAtomicallyDirectorySyncIsBestEffort(t *testing.T) {
	for _, phase := range []string{"directory-open", "directory-sync"} {
		t.Run(phase, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "snapshot.json")
			if err := writeJoinAccuracySnapshotAtomicallyWithOps(path, []byte("committed"), faultJoinAccuracyFileOps{failPhase: phase}); err != nil {
				t.Fatalf("directory operations are documented best-effort after rename: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != "committed" {
				t.Fatalf("renamed snapshot = %q, want committed", data)
			}
		})
	}
}

func TestFileJoinOrderAccuracyStorePrimaryRenameFailureKeepsRecoveryGeneration(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	store.fileOps = faultJoinAccuracyFileOps{failPhase: "rename", renameTarget: store.Path}
	if err := store.Save(snapshot); err == nil {
		t.Fatal("injected primary rename failure must be returned")
	}
	primary, err := readJoinAccuracySnapshotFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := readJoinAccuracySnapshotFile(store.Path + ".previous")
	if err != nil {
		t.Fatal(err)
	}
	if primary.Generation != 1 || previous.Generation != 1 {
		t.Fatalf("failed primary replacement lost recovery generation: primary=%d previous=%d", primary.Generation, previous.Generation)
	}
	result, err := store.LoadWithReport()
	if err != nil {
		t.Fatal(err)
	}
	if result.Snapshot.Generation != 1 {
		t.Fatalf("recovered generation=%d, want 1", result.Snapshot.Generation)
	}
}


type crashJoinAccuracyFileOps struct{}

func (crashJoinAccuracyFileOps) CreateTemp(dir, pattern string) (joinAccuracyAtomicTempFile, error) {
	file, err := (osJoinAccuracyAtomicFileOps{}).CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	return crashAfterSyncJoinAccuracyFile{joinAccuracyAtomicTempFile: file}, nil
}

type crashAfterSyncJoinAccuracyFile struct {
	joinAccuracyAtomicTempFile
}

func (f crashAfterSyncJoinAccuracyFile) Sync() error {
	if err := f.joinAccuracyAtomicTempFile.Sync(); err != nil {
		return err
	}
	os.Exit(73)
	return nil
}

func (crashJoinAccuracyFileOps) Rename(oldPath, newPath string) error {
	return (osJoinAccuracyAtomicFileOps{}).Rename(oldPath, newPath)
}
func (crashJoinAccuracyFileOps) Remove(path string) error {
	return (osJoinAccuracyAtomicFileOps{}).Remove(path)
}
func (crashJoinAccuracyFileOps) OpenDir(path string) (joinAccuracyAtomicDirectory, error) {
	return (osJoinAccuracyAtomicFileOps{}).OpenDir(path)
}

func TestJoinAccuracyAtomicWriterCrashHelper(t *testing.T) {
	path := os.Getenv("GO_M_JOIN_ACCURACY_CRASH_PATH")
	if path == "" {
		return
	}
	_ = writeJoinAccuracySnapshotAtomicallyWithOps(path, []byte("uncommitted"), crashJoinAccuracyFileOps{})
	os.Exit(0)
}

func TestFileJoinOrderAccuracyStoreProcessExitBeforeRenameKeepsPrimary(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAccuracyAtomicWriterCrashHelper$")
	cmd.Env = append(os.Environ(), "GO_M_JOIN_ACCURACY_CRASH_PATH="+store.Path)
	output, runErr := cmd.CombinedOutput()
	exitErr, ok := runErr.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 73 {
		t.Fatalf("crash helper exit = %v, output=%s; want exit code 73", runErr, output)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Generation != 1 {
		t.Fatalf("primary generation after pre-rename process exit=%d, want 1", loaded.Generation)
	}
	temps, err := filepath.Glob(filepath.Join(filepath.Dir(store.Path), ".join-accuracy-*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(temps) != 1 {
		t.Fatalf("expected one orphaned temp file after abrupt process exit, got %v", temps)
	}
}


type crashAfterRenameJoinAccuracyFileOps struct {
	mode string
	count int
}

func (crashAfterRenameJoinAccuracyFileOps) CreateTemp(dir, pattern string) (joinAccuracyAtomicTempFile, error) {
	return (osJoinAccuracyAtomicFileOps{}).CreateTemp(dir, pattern)
}

func (ops *crashAfterRenameJoinAccuracyFileOps) Rename(oldPath, newPath string) error {
	if err := (osJoinAccuracyAtomicFileOps{}).Rename(oldPath, newPath); err != nil {
		return err
	}
	ops.count++
	if ops.mode == "backup" && ops.count == 1 {
		os.Exit(74)
	}
	if ops.mode == "primary" && ops.count == 2 {
		os.Exit(75)
	}
	return nil
}

func (crashAfterRenameJoinAccuracyFileOps) Remove(path string) error {
	return (osJoinAccuracyAtomicFileOps{}).Remove(path)
}
func (crashAfterRenameJoinAccuracyFileOps) OpenDir(path string) (joinAccuracyAtomicDirectory, error) {
	return (osJoinAccuracyAtomicFileOps{}).OpenDir(path)
}

func TestJoinAccuracyStoreCrashAfterRenameHelper(t *testing.T) {
	mode := os.Getenv("GO_M_JOIN_ACCURACY_CRASH_AFTER_RENAME")
	if mode == "" {
		return
	}
	path := os.Getenv("GO_M_JOIN_ACCURACY_CRASH_PATH")
	if path == "" {
		os.Exit(76)
	}
	store := &FileJoinOrderAccuracyStore{
		Path: path,
		fileOps: &crashAfterRenameJoinAccuracyFileOps{mode: mode},
	}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		os.Exit(77)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		os.Exit(78)
	}
	if err := store.Save(snapshot); err != nil {
		os.Exit(79)
	}
	os.Exit(0)
}

func TestFileJoinOrderAccuracyStoreProcessExitAfterEachRename(t *testing.T) {
	for _, scenario := range []struct {
		mode       string
		exitCode   int
		wantPrimary uint64
		wantBackup uint64
	}{
		{mode: "backup", exitCode: 74, wantPrimary: 1, wantBackup: 1},
		{mode: "primary", exitCode: 75, wantPrimary: 2, wantBackup: 1},
	} {
		t.Run(scenario.mode, func(t *testing.T) {
			store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
			tracker, err := NewJoinOrderAccuracyTracker(3)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := tracker.Export()
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Save(snapshot); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAccuracyStoreCrashAfterRenameHelper$")
			cmd.Env = append(os.Environ(),
				"GO_M_JOIN_ACCURACY_CRASH_AFTER_RENAME="+scenario.mode,
				"GO_M_JOIN_ACCURACY_CRASH_PATH="+store.Path,
			)
			output, runErr := cmd.CombinedOutput()
			exitErr, ok := runErr.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != scenario.exitCode {
				t.Fatalf("crash helper exit=%v output=%s; want %d", runErr, output, scenario.exitCode)
			}
			primary, err := readJoinAccuracySnapshotFile(store.Path)
			if err != nil {
				t.Fatal(err)
			}
			previous, err := readJoinAccuracySnapshotFile(store.Path + ".previous")
			if err != nil {
				t.Fatal(err)
			}
			if primary.Generation != scenario.wantPrimary || previous.Generation != scenario.wantBackup {
				t.Fatalf("post-crash generations primary=%d previous=%d; want %d/%d", primary.Generation, previous.Generation, scenario.wantPrimary, scenario.wantBackup)
			}
			owner, err := os.ReadFile(filepath.Join(store.Path+".io.lock", "owner"))
			if err != nil {
				t.Fatalf("read crashed writer I/O lock owner: %v", err)
			}
			if err := RecoverStaleJoinOrderAccuracyIOLock(store.Path, string(owner), true); err != nil {
				t.Fatalf("recover I/O lock left by crashed writer: %v", err)
			}
			loaded, err := store.LoadWithReport()
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Snapshot.Generation != scenario.wantPrimary || loaded.Report.Source != store.Path {
				t.Fatalf("recovery selected generation=%d source=%q; want primary generation %d", loaded.Snapshot.Generation, loaded.Report.Source, scenario.wantPrimary)
			}
		})
	}
}

func TestFileJoinOrderAccuracyStoreCleanupOrphanedTempFiles(t *testing.T) {
	dir := t.TempDir()
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(dir, "accuracy.json")}
	stale := filepath.Join(dir, joinAccuracyTempPrefix(store.Path)+"stale.tmp")
	fresh := filepath.Join(dir, joinAccuracyTempPrefix(store.Path)+"fresh.tmp")
	unrelated := filepath.Join(dir, ".other-stale.tmp")
	legacyUnscoped := filepath.Join(dir, ".join-accuracy-legacy.tmp")
	staleDir := filepath.Join(dir, joinAccuracyTempPrefix(store.Path)+"directory.tmp")
	otherStore := &FileJoinOrderAccuracyStore{Path: filepath.Join(dir, "other-accuracy.json")}
	otherStoreTemp := filepath.Join(dir, joinAccuracyTempPrefix(otherStore.Path)+"stale.tmp")
	for _, path := range []string{stale, fresh, unrelated, legacyUnscoped, otherStoreTemp} {
		if err := os.WriteFile(path, []byte("orphan"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(staleDir, 0700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(otherStoreTemp, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(legacyUnscoped, old, old); err != nil {
		t.Fatal(err)
	}
	removed, err := store.CleanupOrphanedTempFiles(time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d, want 1", removed)
	}
	for _, path := range []string{stale} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stale temp still exists or stat failed: %s: %v", path, err)
		}
	}
	for _, path := range []string{fresh, unrelated, legacyUnscoped, otherStoreTemp, staleDir} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("non-orphan candidate %s was changed: %v", path, err)
		}
	}
}

func TestFileJoinOrderAccuracyStoreCleanupRequiresConfirmationAndLifecycleLock(t *testing.T) {
	dir := t.TempDir()
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(dir, "accuracy.json"), LockTimeout: 30 * time.Millisecond}
	stale := filepath.Join(dir, joinAccuracyTempPrefix(store.Path)+"stale.tmp")
	if err := os.WriteFile(stale, []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CleanupOrphanedTempFiles(time.Hour, false); err == nil {
		t.Fatal("cleanup without unmanaged-writer confirmation must fail")
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CleanupOrphanedTempFiles(time.Hour, true); err == nil {
		t.Fatal("cleanup must not run while another lifecycle owner holds the lock")
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatalf("stale file was removed despite lock contention: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	removed, err := store.CleanupOrphanedTempFiles(time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed after lock release=%d, want 1", removed)
	}
}

func TestFileJoinOrderAccuracyStoreConcurrentSaveAndLoad(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	const writers = 4
	const savesPerWriter = 12
	var wg sync.WaitGroup
	errs := make(chan error, writers*savesPerWriter+2*writers*savesPerWriter)
	for writer := 0; writer < writers; writer++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < savesPerWriter; i++ {
				if err := store.Save(snapshot); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	for reader := 0; reader < 2; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < writers*savesPerWriter; i++ {
				if _, err := store.Load(); err != nil {
					// Save retains the previous slot before replacing the
					// primary, so a committed generation always leaves at
					// least one readable slot. None can be readable only
					// before the first save commits, which the readers race
					// against because they start with the writers.
					if errors.Is(err, ErrJoinOrderAccuracySnapshotNotFound) {
						continue
					}
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	wantGeneration := uint64(writers * savesPerWriter)
	if loaded.Generation != wantGeneration {
		t.Fatalf("final generation=%d, want %d", loaded.Generation, wantGeneration)
	}
}


func TestFileJoinOrderAccuracyStoreCleanupRejectsInvalidAgeAndMissingDirectory(t *testing.T) {
	missingStore := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "missing", "accuracy.json")}
	if removed, err := missingStore.CleanupOrphanedTempFiles(time.Hour, true); err != nil || removed != 0 {
		t.Fatalf("cleanup of missing directory = (%d, %v), want (0, nil)", removed, err)
	}
	existingStore := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	for _, age := range []time.Duration{0, -time.Second} {
		if _, err := existingStore.CleanupOrphanedTempFiles(age, true); err == nil {
			t.Fatalf("cleanup age %s must be rejected", age)
		}
	}
}


func TestJoinAccuracyConcurrentStoreSaveHelper(t *testing.T) {
	path := os.Getenv("GO_M_JOIN_ACCURACY_CONCURRENT_SAVE_PATH")
	if path == "" {
		return
	}
	count := 20
	store := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 10 * time.Second}
	if os.Getenv("GO_M_JOIN_ACCURACY_CONCURRENT_LOAD") == "1" {
		for i := 0; i < 60; i++ {
			if _, err := store.Load(); err != nil {
				t.Fatalf("load iteration %d: %v", i, err)
			}
		}
		return
	}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		if err := store.Save(snapshot); err != nil {
			t.Fatalf("save iteration %d: %v", i, err)
		}
	}
}

func TestFileJoinOrderAccuracyStoreSerializesIndependentProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	store := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 10 * time.Second}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}

	const processes = 3
	const savesPerProcess = 20
	commands := make([]*exec.Cmd, 0, processes+1)
	reader := exec.Command(os.Args[0], "-test.run=^TestJoinAccuracyConcurrentStoreSaveHelper$")
	reader.Env = append(os.Environ(), "GO_M_JOIN_ACCURACY_CONCURRENT_SAVE_PATH="+path, "GO_M_JOIN_ACCURACY_CONCURRENT_LOAD=1")
	if err := reader.Start(); err != nil {
		t.Fatalf("start reader process: %v", err)
	}
	commands = append(commands, reader)
	for i := 0; i < processes; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAccuracyConcurrentStoreSaveHelper$")
		cmd.Env = append(os.Environ(), "GO_M_JOIN_ACCURACY_CONCURRENT_SAVE_PATH="+path)
		if err := cmd.Start(); err != nil {
			t.Fatalf("start writer process %d: %v", i, err)
		}
		commands = append(commands, cmd)
	}
	for i, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("concurrent process %d failed: %v", i, err)
		}
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := uint64(1 + processes*savesPerProcess)
	if loaded.Generation != want {
		t.Fatalf("final generation=%d, want %d after %d independent processes", loaded.Generation, want, processes)
	}
	for _, suffix := range []string{".lock", ".io.lock"} {
		if _, err := os.Stat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("lock artifact %q remains after successful operations: %v", suffix, err)
		}
	}
}


func TestFileJoinOrderAccuracyStoreOperationsRespectIOLockTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	store := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 25 * time.Millisecond}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	lockStore := &FileJoinOrderAccuracyStore{Path: path + ".io", LockTimeout: time.Second}
	release, err := lockStore.AcquireLifecycleLock()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Save should time out while another process owns the I/O lock, got %v", err)
	}
	if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Load should time out while another process owns the I/O lock, got %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatalf("Save should succeed after I/O lock release: %v", err)
	}
}
