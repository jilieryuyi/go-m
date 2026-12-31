package runtime

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestJoinExecutionFeedbackStoreAddIsIdempotentAndDetectsConflict(t *testing.T) {
	var store JoinExecutionFeedbackStore
	feedback := JoinExecutionFeedback{
		PlanID: "plan-a", ExecutionID: "exec-1",
		ObservedAt: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC),
		ActualRowsAfterStep: []uint64{10, 20},
	}
	inserted, err := store.Add(feedback)
	if err != nil || !inserted {
		t.Fatalf("first Add = (%v, %v), want (true, nil)", inserted, err)
	}
	inserted, err = store.Add(feedback.Clone())
	if err != nil || inserted {
		t.Fatalf("identical Add = (%v, %v), want (false, nil)", inserted, err)
	}
	conflict := feedback.Clone()
	conflict.ActualRowsAfterStep[1]++
	if inserted, err = store.Add(conflict); err == nil || inserted {
		t.Fatalf("conflicting Add = (%v, %v), want error", inserted, err)
	}
	if count, _ := store.Count("plan-a"); count != 1 {
		t.Fatalf("count=%d, want 1", count)
	}
}

func TestJoinExecutionFeedbackStorePartitionsPlansAndDetachesSnapshots(t *testing.T) {
	var store JoinExecutionFeedbackStore
	first := JoinExecutionFeedback{PlanID: "a", ExecutionID: "same-id", ActualRowsAfterStep: []uint64{1}}
	second := JoinExecutionFeedback{PlanID: "b", ExecutionID: "same-id", ActualRowsAfterStep: []uint64{2}}
	if _, err := store.Add(first); err != nil { t.Fatal(err) }
	if _, err := store.Add(second); err != nil { t.Fatal(err) }

	snapshot, err := store.Snapshot("a")
	if err != nil { t.Fatal(err) }
	snapshot[0].ActualRowsAfterStep[0] = 99
	again, err := store.Snapshot("a")
	if err != nil { t.Fatal(err) }
	if again[0].ActualRowsAfterStep[0] != 1 {
		t.Fatal("snapshot mutation leaked into stored feedback")
	}
	if count, _ := store.Count("b"); count != 1 {
		t.Fatalf("other plan count=%d, want 1", count)
	}
}

func TestJoinExecutionFeedbackStoreSnapshotHasStableOrder(t *testing.T) {
	var store JoinExecutionFeedbackStore
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	for _, sample := range []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "z", ObservedAt: now},
		{PlanID: "p", ExecutionID: "b", ObservedAt: now},
		{PlanID: "p", ExecutionID: "unknown"},
		{PlanID: "p", ExecutionID: "a", ObservedAt: now},
	} {
		if _, err := store.Add(sample); err != nil { t.Fatal(err) }
	}
	got, err := store.Snapshot("p")
	if err != nil { t.Fatal(err) }
	want := []string{"unknown", "a", "b", "z"}
	for i, id := range want {
		if got[i].ExecutionID != id {
			t.Fatalf("snapshot order[%d]=%q, want %q", i, got[i].ExecutionID, id)
		}
	}
}

func TestJoinExecutionFeedbackStoreRetainIsAtomicAndPlanScoped(t *testing.T) {
	var store JoinExecutionFeedbackStore
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for i, age := range []time.Duration{-2 * time.Hour, -10 * time.Minute, -time.Minute} {
		_, err := store.Add(JoinExecutionFeedback{
			PlanID: "p", ExecutionID: fmt.Sprintf("e%d", i),
			ObservedAt: now.Add(age), ActualRowsAfterStep: []uint64{uint64(i + 1)},
		})
		if err != nil { t.Fatal(err) }
	}
	_, err := store.Add(JoinExecutionFeedback{PlanID: "other", ExecutionID: "keep"})
	if err != nil { t.Fatal(err) }

	result, err := store.Retain("p", JoinExecutionFeedbackRetentionPolicy{
		Now: now, MaxAge: time.Hour, MaxSamples: 1,
	})
	if err != nil { t.Fatal(err) }
	if result.DroppedExpired != 1 || result.DroppedByCapacity != 1 || len(result.Retained) != 1 {
		t.Fatalf("unexpected retention result: %+v", result)
	}
	got, err := store.Snapshot("p")
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].ExecutionID != "e2" {
		t.Fatalf("stored retained evidence = %+v", got)
	}
	if count, _ := store.Count("other"); count != 1 {
		t.Fatalf("unrelated plan was affected: count=%d", count)
	}
}

func TestJoinExecutionFeedbackStoreConcurrentIdempotentAdds(t *testing.T) {
	var store JoinExecutionFeedbackStore
	feedback := JoinExecutionFeedback{PlanID: "p", ExecutionID: "shared", ActualRowsAfterStep: []uint64{7}}
	const workers = 64
	var wg sync.WaitGroup
	wg.Add(workers)
	errs := make(chan error, workers)
	inserted := make(chan bool, workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			ok, err := store.Add(feedback)
			if err != nil { errs <- err; return }
			inserted <- ok
		}()
	}
	wg.Wait()
	close(errs)
	close(inserted)
	for err := range errs { t.Errorf("concurrent Add: %v", err) }
	insertCount := 0
	for ok := range inserted { if ok { insertCount++ } }
	if insertCount != 1 {
		t.Fatalf("successful insertions=%d, want exactly one", insertCount)
	}
	if count, _ := store.Count("p"); count != 1 {
		t.Fatalf("stored count=%d, want 1", count)
	}
}

func TestJoinExecutionFeedbackStoreConcurrentIndependentWritesAndSnapshots(t *testing.T) {
	var store JoinExecutionFeedbackStore
	const writers = 24
	const perWriter = 20
	var wg sync.WaitGroup
	errs := make(chan error, writers*perWriter)
	for worker := 0; worker < writers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for n := 0; n < perWriter; n++ {
				_, err := store.Add(JoinExecutionFeedback{
					PlanID: "p", ExecutionID: fmt.Sprintf("%02d-%02d", worker, n),
					ActualRowsAfterStep: []uint64{uint64(worker*perWriter + n)},
				})
				if err != nil { errs <- err }
				if _, err := store.Snapshot("p"); err != nil { errs <- err }
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs { t.Errorf("concurrent store operation: %v", err) }
	if count, _ := store.Count("p"); count != writers*perWriter {
		t.Fatalf("stored count=%d, want %d", count, writers*perWriter)
	}
}


func TestJoinExecutionFeedbackStoreCalibrateUsesDetachedSnapshot(t *testing.T) {
	var store JoinExecutionFeedbackStore
	for i, rows := range []uint64{10, 20, 30} {
		_, err := store.Add(JoinExecutionFeedback{
			PlanID: "p", ExecutionID: fmt.Sprintf("e%d", i),
			ActualRowsAfterStep: []uint64{rows},
		})
		if err != nil { t.Fatal(err) }
	}
	calibration, err := store.Calibrate("p")
	if err != nil { t.Fatal(err) }
	if calibration.SampleCount != 3 || calibration.MedianRowsAfterStep[0] != 20 {
		t.Fatalf("unexpected calibration: %+v", calibration)
	}
	if _, err := store.Calibrate("missing"); err == nil {
		t.Fatal("expected missing plan calibration to fail")
	}
}

func TestJoinExecutionFeedbackStoreRetainAndCalibrate(t *testing.T) {
	var store JoinExecutionFeedbackStore
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, sample := range []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "expired", ObservedAt: now.Add(-2 * time.Hour), ActualRowsAfterStep: []uint64{900}},
		{PlanID: "p", ExecutionID: "fresh-a", ObservedAt: now.Add(-2 * time.Minute), ActualRowsAfterStep: []uint64{10}},
		{PlanID: "p", ExecutionID: "fresh-b", ObservedAt: now.Add(-time.Minute), ActualRowsAfterStep: []uint64{20}},
	} {
		if _, err := store.Add(sample); err != nil { t.Fatal(err) }
	}
	calibration, retained, err := store.RetainAndCalibrate("p", JoinExecutionFeedbackRetentionPolicy{
		Now: now, MaxAge: time.Hour, MaxSamples: 2,
	})
	if err != nil { t.Fatal(err) }
	if retained.DroppedExpired != 1 || calibration.SampleCount != 2 || calibration.MedianRowsAfterStep[0] != 15 {
		t.Fatalf("unexpected retained calibration: retained=%+v calibration=%+v", retained, calibration)
	}
	if count, _ := store.Count("p"); count != 2 {
		t.Fatalf("post-retention store count=%d, want 2", count)
	}
}


func TestJoinExecutionFeedbackStoreFailedRetentionDoesNotMutateState(t *testing.T) {
	var store JoinExecutionFeedbackStore
	_, err := store.Add(JoinExecutionFeedback{PlanID: "p", ExecutionID: "e"})
	if err != nil { t.Fatal(err) }
	if _, err := store.Retain("p", JoinExecutionFeedbackRetentionPolicy{MaxSamples: 0}); err == nil {
		t.Fatal("expected invalid retention policy to fail")
	}
	snapshot, err := store.Snapshot("p")
	if err != nil { t.Fatal(err) }
	if len(snapshot) != 1 || snapshot[0].ExecutionID != "e" {
		t.Fatalf("failed retention changed store contents: %+v", snapshot)
	}
}

func TestJoinExecutionFeedbackStoreConcurrentRetentionAndAdds(t *testing.T) {
	var store JoinExecutionFeedbackStore
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	const writers = 8
	const perWriter = 25
	var wg sync.WaitGroup
	errs := make(chan error, writers+1)
	for worker := 0; worker < writers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for n := 0; n < perWriter; n++ {
				_, err := store.Add(JoinExecutionFeedback{
					PlanID: "p", ExecutionID: fmt.Sprintf("%d-%d", worker, n),
					ObservedAt: now.Add(-time.Duration(n) * time.Second),
					ActualRowsAfterStep: []uint64{uint64(n)},
				})
				if err != nil { errs <- err; return }
			}
		}(worker)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_, err := store.Retain("p", JoinExecutionFeedbackRetentionPolicy{
				Now: now, MaxAge: time.Hour, MaxSamples: writers * perWriter,
			})
			if err != nil { errs <- err; return }
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs { t.Errorf("concurrent retention/add: %v", err) }
	if count, _ := store.Count("p"); count != writers*perWriter {
		t.Fatalf("store count=%d, want all %d concurrent inserts retained", count, writers*perWriter)
	}
}


func TestJoinExecutionFeedbackStoreAddBatchIsAtomicAndIdempotent(t *testing.T) {
	var store JoinExecutionFeedbackStore
	existing := JoinExecutionFeedback{PlanID: "p", ExecutionID: "existing", ActualRowsAfterStep: []uint64{1}}
	if _, err := store.Add(existing); err != nil { t.Fatal(err) }
	batch := []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "new-a", ActualRowsAfterStep: []uint64{2}},
		{PlanID: "p", ExecutionID: "new-a", ActualRowsAfterStep: []uint64{2}},
		{PlanID: "q", ExecutionID: "new-b", ActualRowsAfterStep: []uint64{3}},
	}
	inserted, err := store.AddBatch(batch)
	if err != nil || inserted != 2 {
		t.Fatalf("AddBatch = (%d, %v), want (2, nil)", inserted, err)
	}
	inserted, err = store.AddBatch(batch)
	if err != nil || inserted != 0 {
		t.Fatalf("repeated AddBatch = (%d, %v), want (0, nil)", inserted, err)
	}
	conflicting := []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "would-be-new", ActualRowsAfterStep: []uint64{4}},
		{PlanID: "p", ExecutionID: "existing", ActualRowsAfterStep: []uint64{999}},
	}
	if inserted, err = store.AddBatch(conflicting); err == nil || inserted != 0 {
		t.Fatalf("conflicting batch = (%d, %v), want atomic error", inserted, err)
	}
	if count, _ := store.Count("p"); count != 2 {
		t.Fatalf("conflicting batch partially inserted; p count=%d", count)
	}
	if count, _ := store.Count("q"); count != 1 {
		t.Fatalf("q count=%d, want 1", count)
	}
}

func TestJoinExecutionFeedbackStoreAddBatchRejectsConflictingDuplicatesInsideBatch(t *testing.T) {
	var store JoinExecutionFeedbackStore
	batch := []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "same", ActualRowsAfterStep: []uint64{1}},
		{PlanID: "p", ExecutionID: "same", ActualRowsAfterStep: []uint64{2}},
	}
	if inserted, err := store.AddBatch(batch); err == nil || inserted != 0 {
		t.Fatalf("conflicting duplicate batch = (%d, %v), want error", inserted, err)
	}
	if stats := store.Stats(); stats.PlanCount != 0 || stats.ExecutionCount != 0 {
		t.Fatalf("invalid batch mutated empty store: %+v", stats)
	}
}

func TestJoinExecutionFeedbackStoreDeleteClearAndStats(t *testing.T) {
	var store JoinExecutionFeedbackStore
	batch := []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "a"},
		{PlanID: "p", ExecutionID: "b"},
		{PlanID: "q", ExecutionID: "c"},
	}
	if n, err := store.AddBatch(batch); err != nil || n != 3 {
		t.Fatalf("AddBatch = (%d, %v)", n, err)
	}
	if stats := store.Stats(); stats.PlanCount != 2 || stats.ExecutionCount != 3 {
		t.Fatalf("initial stats = %+v", stats)
	}
	if deleted, err := store.Delete("p", "a"); err != nil || !deleted {
		t.Fatalf("Delete existing = (%v, %v)", deleted, err)
	}
	if deleted, err := store.Delete("p", "missing"); err != nil || deleted {
		t.Fatalf("Delete missing = (%v, %v)", deleted, err)
	}
	if n, err := store.ClearPlan("p"); err != nil || n != 1 {
		t.Fatalf("ClearPlan = (%d, %v), want (1, nil)", n, err)
	}
	if stats := store.Stats(); stats.PlanCount != 1 || stats.ExecutionCount != 1 {
		t.Fatalf("final stats = %+v", stats)
	}
	if n, err := store.ClearPlan("q"); err != nil || n != 1 {
		t.Fatalf("ClearPlan q = (%d, %v)", n, err)
	}
	if stats := store.Stats(); stats.PlanCount != 0 || stats.ExecutionCount != 0 {
		t.Fatalf("empty stats = %+v", stats)
	}
}

func TestJoinExecutionFeedbackStoreConcurrentBatchWrites(t *testing.T) {
	var store JoinExecutionFeedbackStore
	const workers = 16
	const batchSize = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			batch := make([]JoinExecutionFeedback, batchSize)
			for n := range batch {
				batch[n] = JoinExecutionFeedback{
					PlanID: fmt.Sprintf("plan-%d", worker%4),
					ExecutionID: fmt.Sprintf("worker-%d-exec-%d", worker, n),
					ActualRowsAfterStep: []uint64{uint64(worker*batchSize+n)},
				}
			}
			if inserted, err := store.AddBatch(batch); err != nil {
				errs <- err
			} else if inserted != batchSize {
				errs <- fmt.Errorf("worker %d inserted %d, want %d", worker, inserted, batchSize)
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs { t.Error(err) }
	if stats := store.Stats(); stats.PlanCount != 4 || stats.ExecutionCount != workers*batchSize {
		t.Fatalf("concurrent batch stats = %+v", stats)
	}
}


func TestJoinExecutionFeedbackStorePlanVersionsAreIsolated(t *testing.T) {
	var store JoinExecutionFeedbackStore
	planA := "version-isolation-a"
	slotA := joinExecutionFeedbackStoreVersionSlot(planA)
	planB := ""
	for i := 0; i < 256; i++ {
		candidate := fmt.Sprintf("version-isolation-%d", i)
		if joinExecutionFeedbackStoreVersionSlot(candidate) != slotA {
			planB = candidate
			break
		}
	}
	if planB == "" {
		t.Fatal("failed to find a plan in a distinct generation slot")
	}
	slotB := joinExecutionFeedbackStoreVersionSlot(planB)
	if slotA == slotB {
		t.Fatal("test plans unexpectedly share a generation slot")
	}

	if _, err := store.Add(JoinExecutionFeedback{PlanID: planA, ExecutionID: "a"}); err != nil {
		t.Fatal(err)
	}
	versionA := store.versions[slotA]
	if _, err := store.Add(JoinExecutionFeedback{PlanID: planB, ExecutionID: "b"}); err != nil {
		t.Fatal(err)
	}
	if store.versions[slotA] != versionA {
		t.Fatalf("unrelated plan write changed slot A generation: got %d, want %d", store.versions[slotA], versionA)
	}
	if store.versions[slotB] != 1 {
		t.Fatalf("slot B generation=%d, want 1", store.versions[slotB])
	}
}

func TestJoinExecutionFeedbackStoreBatchAdvancesOnlyChangedSlots(t *testing.T) {
	var store JoinExecutionFeedbackStore
	planA := "batch-version-a"
	slotA := joinExecutionFeedbackStoreVersionSlot(planA)
	planB := ""
	for i := 0; i < 256; i++ {
		candidate := fmt.Sprintf("batch-version-%d", i)
		if joinExecutionFeedbackStoreVersionSlot(candidate) != slotA {
			planB = candidate
			break
		}
	}
	if planB == "" {
		t.Fatal("failed to find a plan in a distinct generation slot")
	}
	slotB := joinExecutionFeedbackStoreVersionSlot(planB)
	if _, err := store.Add(JoinExecutionFeedback{PlanID: planA, ExecutionID: "existing"}); err != nil {
		t.Fatal(err)
	}
	beforeA := store.versions[slotA]
	inserted, err := store.AddBatch([]JoinExecutionFeedback{
		{PlanID: planA, ExecutionID: "existing"},
		{PlanID: planB, ExecutionID: "new"},
	})
	if err != nil || inserted != 1 {
		t.Fatalf("AddBatch = (%d, %v), want (1, nil)", inserted, err)
	}
	if store.versions[slotA] != beforeA {
		t.Fatalf("idempotent batch item advanced slot A: got %d, want %d", store.versions[slotA], beforeA)
	}
	if store.versions[slotB] != 1 {
		t.Fatalf("new partition generation=%d, want 1", store.versions[slotB])
	}
}


func TestJoinExecutionFeedbackStoreRetainLockedFallbackCommitsAtomically(t *testing.T) {
	var store JoinExecutionFeedbackStore
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, sample := range []JoinExecutionFeedback{
		{PlanID: "p", ExecutionID: "expired", ObservedAt: now.Add(-2 * time.Hour), ActualRowsAfterStep: []uint64{900}},
		{PlanID: "p", ExecutionID: "fresh", ObservedAt: now.Add(-time.Minute), ActualRowsAfterStep: []uint64{10}},
	} {
		if _, err := store.Add(sample); err != nil {
			t.Fatal(err)
		}
	}

	store.mu.Lock()
	result, err := store.retainLocked("p", JoinExecutionFeedbackRetentionPolicy{
		Now: now, MaxAge: time.Hour, MaxSamples: 1,
	})
	store.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if result.DroppedExpired != 1 || len(result.Retained) != 1 || result.Retained[0].ExecutionID != "fresh" {
		t.Fatalf("unexpected fallback retention result: %+v", result)
	}
	if count, _ := store.Count("p"); count != 1 {
		t.Fatalf("fallback stored count=%d, want 1", count)
	}
}

func TestJoinExecutionFeedbackStoreRetainLockedFallbackPreservesStateOnError(t *testing.T) {
	var store JoinExecutionFeedbackStore
	if _, err := store.Add(JoinExecutionFeedback{PlanID: "p", ExecutionID: "keep"}); err != nil {
		t.Fatal(err)
	}
	before := store.versions[joinExecutionFeedbackStoreVersionSlot("p")]
	store.mu.Lock()
	_, err := store.retainLocked("p", JoinExecutionFeedbackRetentionPolicy{MaxSamples: 0})
	store.mu.Unlock()
	if err == nil {
		t.Fatal("expected invalid retention policy to fail")
	}
	if store.versions[joinExecutionFeedbackStoreVersionSlot("p")] != before {
		t.Fatal("failed fallback retention advanced generation")
	}
	if count, _ := store.Count("p"); count != 1 {
		t.Fatalf("failed fallback retention changed store count=%d, want 1", count)
	}
}
