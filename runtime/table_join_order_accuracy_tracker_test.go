package runtime

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand"
	"sync"
	"testing"
	"time"
)

func accuracyFixture(t *testing.T) ([]JoinOrderRelation, []JoinOrderPredicate, JoinOrderPlan, string) {
	t.Helper()
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 100, DistinctKeys: map[string]uint64{"a": 10}},
		{Name: "B", Rows: 100, DistinctKeys: map[string]uint64{"b": 10}},
		{Name: "C", Rows: 100, DistinctKeys: map[string]uint64{"c": 10}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "b", RightKey: "c"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	return relations, predicates, plan, "plan-fingerprint"
}

func TestJoinOrderAccuracyTrackerAggregatesPerStageErrors(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(4)
	if err != nil {
		t.Fatal(err)
	}
	actual := append([]uint64(nil), plan.EstimatedRowsAfterStep...)
	for i := range actual {
		actual[i] = actual[i] * 2
	}
	for _, id := range []string{"run-1", "run-2"} {
		feedback, _ := NewJoinExecutionFeedbackForExecution(planID, id, actual)
		if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := tracker.Snapshot()
	if len(snapshot) != len(plan.EstimatedRowsAfterStep) {
		t.Fatalf("stage summaries=%d", len(snapshot))
	}
	for _, accuracy := range snapshot {
		if accuracy.SampleCount != 2 || accuracy.MeanAbsoluteErrorPercent != 50 {
			t.Fatalf("unexpected accuracy summary: %+v", accuracy)
		}
	}
	for key := range snapshot {
		delete(snapshot, key)
		break
	}
	if len(tracker.Snapshot()) != len(plan.EstimatedRowsAfterStep) {
		t.Fatal("snapshot must be detached")
	}
}

func TestJoinOrderAccuracyTrackerRejectsDuplicateAndMismatchedExecutions(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(2)
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "same", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err == nil {
		t.Fatal("duplicate execution must be rejected")
	}
	other, _ := NewJoinExecutionFeedbackForExecution("other", "other", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, other); err == nil {
		t.Fatal("plan mismatch must be rejected")
	}
	short, _ := NewJoinExecutionFeedbackForExecution(planID, "short", []uint64{1})
	if err := tracker.Observe(planID, relations, predicates, plan, short); err == nil {
		t.Fatal("stage mismatch must be rejected")
	}
}

func TestJoinOrderAccuracyTrackerBoundsRollingWindow(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(2)
	for _, id := range []string{"one", "two", "three"} {
		feedback, _ := NewJoinExecutionFeedbackForExecution(planID, id, plan.EstimatedRowsAfterStep)
		if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
			t.Fatal(err)
		}
	}
	for _, accuracy := range tracker.Snapshot() {
		if accuracy.SampleCount != 2 {
			t.Fatalf("rolling sample count=%d", accuracy.SampleCount)
		}
	}
	// The oldest execution ID has left the bounded deduplication window.
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "one", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatalf("evicted execution ID should be reusable: %v", err)
	}
}

func TestOptimizeInnerJoinOrderWithAccuracyTracker(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(8)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		feedback, _ := NewJoinExecutionFeedbackForExecution(planID, string(rune('a'+i)), plan.EstimatedRowsAfterStep)
		if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
			t.Fatal(err)
		}
	}
	fingerprints := make([]string, len(plan.EstimatedRowsAfterStep))
	for i := range fingerprints {
		fingerprints[i], _ = joinOrderStageFingerprint(relations, predicates, plan.RelationOrder[:i+2])
	}
	stageFeedback := make([]JoinOrderStageFeedback, 0, len(fingerprints))
	for _, fp := range fingerprints {
		stageFeedback = append(stageFeedback, JoinOrderStageFeedback{
			StageFingerprint: fp,
			SampleCount:      3,
			ObservedRows:     plan.EstimatedRowsAfterStep[len(stageFeedback)],
			WeightPercent:    100,
			ObservedAt:       now,
		})
	}
	got, err := OptimizeInnerJoinOrderWithAccuracyTracker(relations, predicates, stageFeedback, tracker,
		JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{MinAccuracySamples: 3, MaxMeanAbsoluteErrorPercent: 50, MaxEstimatedWorkRegressionPercent: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.RelationOrder) != len(plan.RelationOrder) {
		t.Fatal("tracked optimizer returned malformed plan")
	}
}

func TestNewJoinOrderAccuracyTrackerRequiresBound(t *testing.T) {
	if _, err := NewJoinOrderAccuracyTracker(0); err == nil {
		t.Fatal("zero capacity must be rejected")
	}
}

func TestJoinOrderAccuracyTrackerHandlesZeroAndOverflowCardinalities(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(3)
	observed := make([]uint64, len(plan.EstimatedRowsAfterStep))
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "zero", observed)
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}
	for _, accuracy := range tracker.Snapshot() {
		if accuracy.MeanAbsoluteErrorPercent != ^uint64(0) {
			t.Fatalf("nonzero estimate against zero actual should be infinite error, got %d", accuracy.MeanAbsoluteErrorPercent)
		}
	}
}

func TestJoinOrderAccuracyTrackerSeparatesStatisticsDrift(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(4)
	feedback, _ := NewJoinExecutionFeedbackForExecution(planID, "before", plan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}
	before := tracker.Snapshot()
	changed := append([]JoinOrderRelation(nil), relations...)
	changed[0].Rows++
	changedPlan, err := OptimizeInnerJoinOrder(changed, predicates)
	if err != nil {
		t.Fatal(err)
	}
	afterFeedback, _ := NewJoinExecutionFeedbackForExecution(planID, "after", changedPlan.EstimatedRowsAfterStep)
	if err := tracker.Observe(planID, changed, predicates, changedPlan, afterFeedback); err != nil {
		t.Fatal(err)
	}
	after := tracker.Snapshot()
	if len(after) <= len(before) {
		t.Fatalf("statistics drift should create new stage identities: before=%d after=%d", len(before), len(after))
	}
}

func TestJoinOrderAccuracyTrackerBoundsDistinctStageFingerprints(t *testing.T) {
	relations, predicates, _, planID := accuracyFixture(t)
	tracker, _ := NewJoinOrderAccuracyTracker(1)
	for i := 0; i < 20; i++ {
		changed := append([]JoinOrderRelation(nil), relations...)
		changed[0].Rows += uint64(i)
		plan, err := OptimizeInnerJoinOrder(changed, predicates)
		if err != nil {
			t.Fatal(err)
		}
		feedback, _ := NewJoinExecutionFeedbackForExecution(planID, string(rune(100+i)), plan.EstimatedRowsAfterStep)
		if err := tracker.Observe(planID, changed, predicates, plan, feedback); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(tracker.Snapshot()); got > 16 {
		t.Fatalf("distinct stage history exceeded its bound: %d", got)
	}
}

func TestJoinOrderAccuracyTrackerRejectsPlansWithoutJoinStages(t *testing.T) {
	tracker, _ := NewJoinOrderAccuracyTracker(2)
	feedback, _ := NewJoinExecutionFeedbackForExecution("plan", "run", nil)
	plan := JoinOrderPlan{RelationOrder: []int{0}}
	if err := tracker.Observe("plan", nil, nil, plan, feedback); err == nil {
		t.Fatal("a plan without Join stages must be rejected")
	}
}


func TestJoinOrderAccuracyTrackerConcurrentObservationsAreAtomic(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	const workers = 32
	tracker, err := NewJoinOrderAccuracyTracker(workers)
	if err != nil {
		t.Fatal(err)
	}

	var wait sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			feedback, feedbackErr := NewJoinExecutionFeedbackForExecution(
				planID, fmt.Sprintf("concurrent-%02d", index), plan.EstimatedRowsAfterStep,
			)
			if feedbackErr != nil {
				errs <- feedbackErr
				return
			}
			if observeErr := tracker.Observe(planID, relations, predicates, plan, feedback); observeErr != nil {
				errs <- observeErr
			}
		}(i)
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent observation failed: %v", err)
	}

	snapshot := tracker.Snapshot()
	if len(snapshot) != len(plan.EstimatedRowsAfterStep) {
		t.Fatalf("concurrent stage summaries=%d, want %d", len(snapshot), len(plan.EstimatedRowsAfterStep))
	}
	for fingerprint, accuracy := range snapshot {
		if accuracy.SampleCount != workers {
			t.Fatalf("stage %s retained %d samples, want %d", fingerprint, accuracy.SampleCount, workers)
		}
		if accuracy.MeanAbsoluteErrorPercent != 0 || accuracy.MaxAbsoluteErrorPercent != 0 {
			t.Fatalf("identical estimates should have zero error: %+v", accuracy)
		}
	}
}

func TestJoinOrderAccuracyTrackerConcurrentDuplicateExecutionHasSingleWinner(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(8)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 24
	var wait sync.WaitGroup
	var successCount int
	var successMu sync.Mutex
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			feedback, feedbackErr := NewJoinExecutionFeedbackForExecution(
				planID, "same-concurrent-execution", plan.EstimatedRowsAfterStep,
			)
			if feedbackErr != nil {
				t.Errorf("construct feedback: %v", feedbackErr)
				return
			}
			if observeErr := tracker.Observe(planID, relations, predicates, plan, feedback); observeErr == nil {
				successMu.Lock()
				successCount++
				successMu.Unlock()
			}
		}()
	}
	wait.Wait()
	if successCount != 1 {
		t.Fatalf("duplicate execution accepted %d times, want exactly one", successCount)
	}
	for fingerprint, accuracy := range tracker.Snapshot() {
		if accuracy.SampleCount != 1 {
			t.Fatalf("stage %s retained %d samples after duplicate race, want 1", fingerprint, accuracy.SampleCount)
		}
	}
}


func TestJoinOrderAccuracyTrackerRejectsZeroCardinalityEvidenceBeforePlanBias(t *testing.T) {
	relations, predicates, baseline, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(8)
	if err != nil {
		t.Fatal(err)
	}

	// A non-zero estimate against an observed zero cardinality is represented
	// by MaxUint64 error. It must never pass an ordinary finite accuracy gate.
	actual := make([]uint64, len(baseline.EstimatedRowsAfterStep))
	for execution := 0; execution < 3; execution++ {
		feedback, feedbackErr := NewJoinExecutionFeedbackForExecution(
			planID, fmt.Sprintf("zero-cardinality-%d", execution), actual,
		)
		if feedbackErr != nil {
			t.Fatal(feedbackErr)
		}
		if observeErr := tracker.Observe(planID, relations, predicates, baseline, feedback); observeErr != nil {
			t.Fatal(observeErr)
		}
	}

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	stageFeedback := make([]JoinOrderStageFeedback, len(baseline.EstimatedRowsAfterStep))
	for stage := range stageFeedback {
		fingerprint, fingerprintErr := joinOrderStageFingerprint(
			relations, predicates, baseline.RelationOrder[:stage+2],
		)
		if fingerprintErr != nil {
			t.Fatal(fingerprintErr)
		}
		stageFeedback[stage] = JoinOrderStageFeedback{
			StageFingerprint: fingerprint,
			SampleCount:      3,
			ObservedRows:     1,
			WeightPercent:    100,
			ObservedAt:       now,
		}
	}

	got, err := OptimizeInnerJoinOrderWithAccuracyTracker(
		relations, predicates, stageFeedback, tracker,
		JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour},
		JoinOrderAdaptiveFeedbackPolicy{
			MinAccuracySamples:                 3,
			MaxMeanAbsoluteErrorPercent:        1000,
			MaxP95AbsoluteErrorPercent:         1000,
			MaxMaximumAbsoluteErrorPercent:     1000,
			MaxEstimatedWorkRegressionPercent:  0,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.EstimatedWork != baseline.EstimatedWork {
		t.Fatalf("zero-cardinality feedback changed baseline work: got %d want %d", got.EstimatedWork, baseline.EstimatedWork)
	}
	if fmt.Sprint(got.RelationOrder) != fmt.Sprint(baseline.RelationOrder) {
		t.Fatalf("zero-cardinality feedback changed baseline order: got %v want %v", got.RelationOrder, baseline.RelationOrder)
	}
	for fingerprint, accuracy := range tracker.Snapshot() {
		if accuracy.MaxAbsoluteErrorPercent != ^uint64(0) {
			t.Fatalf("stage %s lost infinite zero-cardinality error: %+v", fingerprint, accuracy)
		}
	}
}


func TestJoinOrderAccuracyTrackerSeparatesStatisticsGenerations(t *testing.T) {
	relations, predicates, originalPlan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(8)
	if err != nil {
		t.Fatal(err)
	}
	originalFeedback, err := NewJoinExecutionFeedbackForExecution(
		planID, "statistics-generation-old", originalPlan.EstimatedRowsAfterStep,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Observe(planID, relations, predicates, originalPlan, originalFeedback); err != nil {
		t.Fatal(err)
	}

	originalFingerprints := make([]string, len(originalPlan.EstimatedRowsAfterStep))
	for stage := range originalFingerprints {
		originalFingerprints[stage], err = joinOrderStageFingerprint(
			relations, predicates, originalPlan.RelationOrder[:stage+2],
		)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Change base cardinality and key statistics without changing the logical
	// relation/predicate graph. Historical accuracy must remain attached only
	// to the old statistics generation.
	updatedRelations := make([]JoinOrderRelation, len(relations))
	for i, relation := range relations {
		updatedRelations[i] = relation
		updatedRelations[i].DistinctKeys = cloneJoinDistinct(relation.DistinctKeys)
		updatedRelations[i].Rows += uint64(1000 + i*137)
	}
	updatedRelations[0].DistinctKeys["a"] += 3
	updatedPlan, err := OptimizeInnerJoinOrder(updatedRelations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	updatedPlanID := planID + "-statistics-v2"
	updatedFeedback, err := NewJoinExecutionFeedbackForExecution(
		updatedPlanID, "statistics-generation-new", updatedPlan.EstimatedRowsAfterStep,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Observe(updatedPlanID, updatedRelations, predicates, updatedPlan, updatedFeedback); err != nil {
		t.Fatal(err)
	}

	oldSnapshot := tracker.Snapshot()
	for stage, oldFingerprint := range originalFingerprints {
		newFingerprint, fingerprintErr := joinOrderStageFingerprint(
			updatedRelations, predicates, updatedPlan.RelationOrder[:stage+2],
		)
		if fingerprintErr != nil {
			t.Fatal(fingerprintErr)
		}
		if oldFingerprint == newFingerprint {
			t.Fatalf("stage %d fingerprint did not change after statistics update: %s", stage, oldFingerprint)
		}
		if oldSnapshot[oldFingerprint].SampleCount != 1 {
			t.Fatalf("stage %d old generation accuracy was overwritten: %+v", stage, oldSnapshot[oldFingerprint])
		}
		if oldSnapshot[newFingerprint].SampleCount != 1 {
			t.Fatalf("stage %d new generation did not start an independent history: %+v", stage, oldSnapshot[newFingerprint])
		}
	}

	exported, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := RestoreJoinOrderAccuracyTracker(exported)
	if err != nil {
		t.Fatal(err)
	}
	restoredSnapshot := restored.Snapshot()
	if fmt.Sprint(oldSnapshot) != fmt.Sprint(restoredSnapshot) {
		t.Fatalf("statistics-generation histories changed across restore: before=%v after=%v", oldSnapshot, restoredSnapshot)
	}
	duplicate, err := NewJoinExecutionFeedbackForExecution(
		updatedPlanID, "statistics-generation-new", updatedPlan.EstimatedRowsAfterStep,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.Observe(updatedPlanID, updatedRelations, predicates, updatedPlan, duplicate); err == nil {
		t.Fatal("restored tracker accepted a duplicate execution ID")
	}
}


func TestAccuracyTrackerDoesNotApplyOldStatisticsFeedbackToNewPlan(t *testing.T) {
	relations, predicates, oldPlan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(8)
	if err != nil {
		t.Fatal(err)
	}
	oldExecution, err := NewJoinExecutionFeedbackForExecution(
		planID, "old-statistics-execution", oldPlan.EstimatedRowsAfterStep,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Observe(planID, relations, predicates, oldPlan, oldExecution); err != nil {
		t.Fatal(err)
	}

	oldStages := make([]JoinOrderStageFeedback, len(oldPlan.EstimatedRowsAfterStep))
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for stage := range oldStages {
		fingerprint, fingerprintErr := joinOrderStageFingerprint(
			relations, predicates, oldPlan.RelationOrder[:stage+2],
		)
		if fingerprintErr != nil {
			t.Fatal(fingerprintErr)
		}
		oldStages[stage] = JoinOrderStageFeedback{
			StageFingerprint: fingerprint,
			SampleCount:      100,
			ObservedRows:     ^uint64(0) / 4,
			WeightPercent:    100,
			ObservedAt:       now,
		}
	}

	changed := make([]JoinOrderRelation, len(relations))
	for i, relation := range relations {
		changed[i] = relation
		changed[i].DistinctKeys = cloneJoinDistinct(relation.DistinctKeys)
		changed[i].Rows += uint64(500 + i*211)
	}
	changedPlan, err := OptimizeInnerJoinOrder(changed, predicates)
	if err != nil {
		t.Fatal(err)
	}
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples:                1,
		MaxMeanAbsoluteErrorPercent:       100,
		MaxP95AbsoluteErrorPercent:        100,
		MaxMaximumAbsoluteErrorPercent:    100,
		MaxEstimatedWorkRegressionPercent: 10000,
	}
	freshness := JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour}

	got, err := OptimizeInnerJoinOrderWithAccuracyTracker(
		changed, predicates, oldStages, tracker, freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got.RelationOrder) != fmt.Sprint(changedPlan.RelationOrder) ||
		got.EstimatedWork != changedPlan.EstimatedWork {
		t.Fatalf("old-statistics feedback influenced new plan: got order=%v work=%d, baseline order=%v work=%d",
			got.RelationOrder, got.EstimatedWork, changedPlan.RelationOrder, changedPlan.EstimatedWork)
	}
	if got.FeedbackRejectedReason != "" {
		t.Fatalf("unmatched old feedback should be ignored, not reported as a rejected candidate: %q", got.FeedbackRejectedReason)
	}

	// Once the new statistics generation has its own measured executions,
	// matching feedback becomes eligible again. Isolation must not permanently
	// disable adaptation after a statistics refresh.
	actualRows := append([]uint64(nil), changedPlan.EstimatedRowsAfterStep...)
	for i := range actualRows {
		actualRows[i] *= 2
	}
	observeJoinOrderEveryLegalOrder(
		t, tracker, planID+"-statistics-v2", changed, predicates, changedPlan,
		changedPlan.EstimatedRowsAfterStep, actualRows,
	)
	newStages := joinOrderFeedbackForEveryOrderPermutation(
		t, changed, predicates, actualRows, 100, 3, now,
	)
	adapted, err := OptimizeInnerJoinOrderWithAccuracyTracker(
		changed, predicates, newStages, tracker, freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !adapted.FeedbackApplied {
		t.Fatal("fresh feedback from the new statistics generation should be eligible")
	}
	if fmt.Sprint(adapted.EstimatedRowsAfterStep) == fmt.Sprint(changedPlan.EstimatedRowsAfterStep) {
		t.Fatalf("fresh matching feedback did not alter stage estimates: got %v", adapted.EstimatedRowsAfterStep)
	}
}


func TestJoinOrderAccuracyTrackerRetainStageFingerprintsPreservesExecutionDeduplication(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(4)
	if err != nil {
		t.Fatal(err)
	}
	feedback, err := NewJoinExecutionFeedbackForExecution(planID, "retention-execution", plan.EstimatedRowsAfterStep)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}
	if len(plan.EstimatedRowsAfterStep) < 2 {
		t.Fatal("fixture must contain at least two stages")
	}
	keep, err := joinOrderStageFingerprint(relations, predicates, plan.RelationOrder[:2])
	if err != nil {
		t.Fatal(err)
	}
	removed, err := tracker.RetainStageFingerprints([]string{keep, keep})
	if err != nil {
		t.Fatal(err)
	}
	if removed != len(plan.EstimatedRowsAfterStep)-1 {
		t.Fatalf("removed %d fingerprints, want %d", removed, len(plan.EstimatedRowsAfterStep)-1)
	}
	snapshot := tracker.Snapshot()
	if len(snapshot) != 1 {
		t.Fatalf("retained %d stage histories, want 1", len(snapshot))
	}
	if got := snapshot[keep].SampleCount; got != 1 {
		t.Fatalf("retained sample count=%d, want 1", got)
	}
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err == nil {
		t.Fatal("pruning stage history must not permit duplicate execution ingestion")
	}
	exported, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := RestoreJoinOrderAccuracyTracker(exported)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(restored.Snapshot()); got != 1 {
		t.Fatalf("restored retained stage histories=%d, want 1", got)
	}
	if err := restored.Observe(planID, relations, predicates, plan, feedback); err == nil {
		t.Fatal("restored tracker must preserve execution deduplication after pruning")
	}
}

func TestJoinOrderAccuracyTrackerRetainStageFingerprintsRejectsInvalidInputAtomically(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(4)
	if err != nil {
		t.Fatal(err)
	}
	feedback, err := NewJoinExecutionFeedbackForExecution(planID, "retention-atomic", plan.EstimatedRowsAfterStep)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}
	before := tracker.Snapshot()
	if _, err := tracker.RetainStageFingerprints([]string{"valid", ""}); err == nil {
		t.Fatal("empty fingerprint must be rejected")
	}
	after := tracker.Snapshot()
	if len(after) != len(before) {
		t.Fatalf("invalid retention request changed history size: before=%d after=%d", len(before), len(after))
	}
	for fingerprint, accuracy := range before {
		if got, exists := after[fingerprint]; !exists || got != accuracy {
			t.Fatalf("invalid retention request changed stage %q: before=%+v after=%+v", fingerprint, accuracy, got)
		}
	}
	if _, err := (*JoinOrderAccuracyTracker)(nil).RetainStageFingerprints(nil); err == nil {
		t.Fatal("nil tracker must be rejected")
	}
}


func TestJoinOrderAccuracyTrackerFullPruneCanRoundTripAndKeepsExecutionDeduplication(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(4)
	if err != nil {
		t.Fatal(err)
	}
	feedback, err := NewJoinExecutionFeedbackForExecution(planID, "full-prune-execution", plan.EstimatedRowsAfterStep)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
		t.Fatal(err)
	}
	removed, err := tracker.RetainStageFingerprints(nil)
	if err != nil {
		t.Fatal(err)
	}
	if removed != len(plan.EstimatedRowsAfterStep) {
		t.Fatalf("removed %d stage histories, want %d", removed, len(plan.EstimatedRowsAfterStep))
	}
	if got := len(tracker.Snapshot()); got != 0 {
		t.Fatalf("full prune retained %d stage histories, want 0", got)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.ExecutionOrder) != 1 || len(snapshot.StageOrder) != 0 {
		t.Fatalf("unexpected pruned snapshot state: executions=%v stages=%v", snapshot.ExecutionOrder, snapshot.StageOrder)
	}
	restored, err := RestoreJoinOrderAccuracyTracker(snapshot)
	if err != nil {
		t.Fatalf("restore fully pruned tracker: %v", err)
	}
	if err := restored.Observe(planID, relations, predicates, plan, feedback); err == nil {
		t.Fatal("full stage pruning must not erase execution-ID deduplication")
	}
}

func TestRestoreJoinOrderAccuracyTrackerRejectsStageHistoryWithoutExecutions(t *testing.T) {
	snapshot := JoinOrderAccuracySnapshot{
		Version: CurrentJoinOrderAccuracySnapshotVersion,
		MaxSamples: 2,
		MaxStageFingerprints: 32,
		StageSamples: map[string][]uint64{"stage": {1}},
		StageOrder: []string{"stage"},
	}
	if _, err := RestoreJoinOrderAccuracyTracker(snapshot); err == nil {
		t.Fatal("stage evidence without execution history must be rejected")
	}
}


// TestJoinOrderAccuracyArithmeticBoundaries verifies exact ceiling and
// saturation behavior without relying on implementation-specific big integers.
func TestJoinOrderAccuracyArithmeticBoundaries(t *testing.T) {
	max := ^uint64(0)
	cases := []struct { name string; estimated, actual, want uint64 }{
		{name: "exact", estimated: 10, actual: 10, want: 0},
		{name: "round upward", estimated: 2, actual: 3, want: 34},
		{name: "zero estimate", estimated: 0, actual: 7, want: 100},
		{name: "zero actual", estimated: 1, actual: 0, want: max},
		{name: "both zero", estimated: 0, actual: 0, want: 0},
		{name: "large quotient saturates", estimated: max, actual: 1, want: max},
		{name: "large operands remain exact", estimated: max, actual: max, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := joinOrderAccuracyErrorPercent(tc.estimated, tc.actual); got != tc.want {
				t.Fatalf("error percent = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestJoinOrderAccuracyMeanPercentAvoidsOverflow(t *testing.T) {
	max := ^uint64(0)
	cases := []struct { name string; samples []uint64; want uint64 }{
		{name: "empty", samples: nil, want: 0},
		{name: "ceil fractional mean", samples: []uint64{1, 2}, want: 2},
		{name: "overflowing sum", samples: []uint64{max, max}, want: max},
		{name: "wide mixed sum", samples: []uint64{max, 0, 1}, want: (max / 3) + 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := joinOrderAccuracyMeanPercent(tc.samples); got != tc.want {
				t.Fatalf("mean = %d, want %d", got, tc.want)
			}
		})
	}
}


// TestJoinOrderAccuracyArithmeticMatchesBigIntOracle differentially checks
// the allocation-free arithmetic against an arbitrary-precision reference.
func TestJoinOrderAccuracyArithmeticMatchesBigIntOracle(t *testing.T) {
	seed := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		return seed
	}
	max := ^uint64(0)
	for i := 0; i < 4096; i++ {
		estimated, actual := next(), next()
		var want uint64
		if actual == 0 {
			if estimated != 0 {
				want = max
			}
		} else {
			difference := estimated
			if actual > estimated {
				difference = actual - estimated
			} else {
				difference = estimated - actual
			}
			value := new(big.Int).Mul(new(big.Int).SetUint64(difference), big.NewInt(100))
			denominator := new(big.Int).SetUint64(actual)
			remainder := new(big.Int)
			value.QuoRem(value, denominator, remainder)
			if remainder.Sign() > 0 {
				value.Add(value, big.NewInt(1))
			}
			if !value.IsUint64() {
				want = max
			} else {
				want = value.Uint64()
			}
		}
		if got := joinOrderAccuracyErrorPercent(estimated, actual); got != want {
			t.Fatalf("case %d: estimated=%d actual=%d got=%d want=%d", i, estimated, actual, got, want)
		}
	}
}


// TestJoinAccuracyBoundedOrderMaintainsFIFOAcrossCompaction verifies eviction
// order, active-window snapshots, and repeated geometric compaction.
func TestJoinAccuracyBoundedOrderMaintainsFIFOAcrossCompaction(t *testing.T) {
	var order []string
	head := 0
	const capacity = 7
	compactions := 0
	maxHead := 0
	previousHead := 0
	for i := 0; i < 10000; i++ {
		value := fmt.Sprintf("item-%d", i)
		var expired string
		order, expired = pushJoinAccuracyOrder(order, &head, value, capacity)
		if i < capacity {
			if expired != "" {
				t.Fatalf("unexpected eviction at %d: %q", i, expired)
			}
		} else if want := fmt.Sprintf("item-%d", i-capacity); expired != want {
			t.Fatalf("evicted %q at %d, want %q", expired, i, want)
		}
		active := orderedJoinAccuracyStrings(order, head)
		if len(active) > capacity {
			t.Fatalf("active queue length %d exceeds capacity %d", len(active), capacity)
		}
		for j, got := range active {
			want := fmt.Sprintf("item-%d", i-len(active)+1+j)
			if got != want {
				t.Fatalf("active[%d]=%q, want %q at iteration %d", j, got, want, i)
			}
		}
		if head > maxHead {
			maxHead = head
		}
		if head < previousHead {
			compactions++
		}
		previousHead = head
	}
	// Compaction is geometric, so the head settles wherever the last compaction
	// left it rather than returning to zero on a fixed period. What must hold is
	// that it keeps compacting and never grows into the retained capacity; the
	// backing slice is bounded by capacity live entries plus one uncompacted head.
	if compactions == 0 {
		t.Fatal("queue head never compacted across 10000 pushes")
	}
	if maxHead >= capacity {
		t.Fatalf("queue head grew to %d, want below the %d live entries", maxHead, capacity)
	}
	if retained := len(order); retained > 2*capacity-1 {
		t.Fatalf("retained backing slice length %d exceeds the %d bound", retained, 2*capacity-1)
	}
}

func TestJoinAccuracyBoundedOrderCapacityOne(t *testing.T) {
	var order []string
	head := 0
	order, expired := pushJoinAccuracyOrder(order, &head, "first", 1)
	if expired != "" {
		t.Fatalf("first append unexpectedly evicted %q", expired)
	}
	order, expired = pushJoinAccuracyOrder(order, &head, "second", 1)
	if expired != "first" {
		t.Fatalf("evicted %q, want first", expired)
	}
	if got := orderedJoinAccuracyStrings(order, head); fmt.Sprint(got) != "[second]" {
		t.Fatalf("active queue = %v, want [second]", got)
	}
}


// TestJoinAccuracyCircularSamplesPreserveOldestToNewestWindow verifies that
// overwriting a full stage ring retains the newest samples in FIFO order and
// that export/restore preserves the same logical history.
func TestJoinAccuracyCircularSamplesPreserveOldestToNewestWindow(t *testing.T) {
	relations, predicates, plan, planID := accuracyFixture(t)
	tracker, err := NewJoinOrderAccuracyTracker(2)
	if err != nil {
		t.Fatal(err)
	}
	factors := []uint64{2, 4, 5, 10}
	for i, factor := range factors {
		actual := append([]uint64(nil), plan.EstimatedRowsAfterStep...)
		for stage := range actual {
			actual[stage] *= factor
		}
		feedback, feedbackErr := NewJoinExecutionFeedbackForExecution(
			planID, fmt.Sprintf("ring-execution-%d", i), actual,
		)
		if feedbackErr != nil {
			t.Fatal(feedbackErr)
		}
		if observeErr := tracker.Observe(planID, relations, predicates, plan, feedback); observeErr != nil {
			t.Fatal(observeErr)
		}
	}
	for stage := range plan.EstimatedRowsAfterStep {
		fingerprint, fingerprintErr := joinOrderStageFingerprint(
			relations, predicates, plan.RelationOrder[:stage+2],
		)
		if fingerprintErr != nil {
			t.Fatal(fingerprintErr)
		}
		want := []uint64{80, 90}
		got := orderedJoinAccuracySamples(
			tracker.stages[fingerprint], tracker.stageSampleHeads[fingerprint],
		)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("stage %d ring samples=%v, want %v", stage, got, want)
		}
	}
	exported, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	for _, samples := range exported.StageSamples {
		if fmt.Sprint(samples) != "[80 90]" {
			t.Fatalf("exported samples=%v, want [80 90]", samples)
		}
	}
	restored, err := RestoreJoinOrderAccuracyTracker(exported)
	if err != nil {
		t.Fatal(err)
	}
	restoredExport, err := restored.Export()
	if err != nil {
		t.Fatal(err)
	}
	for fingerprint, samples := range exported.StageSamples {
		if fmt.Sprint(restoredExport.StageSamples[fingerprint]) != fmt.Sprint(samples) {
			t.Fatalf("restored stage %q samples=%v, want %v", fingerprint, restoredExport.StageSamples[fingerprint], samples)
		}
	}
}


// TestJoinOrderStageFingerprintsMatchIndependentPrefixOracle ensures the
// batched preparation path preserves every legacy prefix fingerprint exactly.
func TestJoinOrderStageHashWriterMatchesMarshalBytes(t *testing.T) {
	payload := struct {
		Text string
		Values map[string][]uint64
	}{
		Text: "<M> & \"Power Query\" 世界",
		Values: map[string][]uint64{
			"z": {9, 2, 5},
			"a": {1, 3},
		},
	}
	want, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	hasher := sha256.New()
	writer := &joinOrderStageHashWriter{target: hasher}
	encoder := json.NewEncoder(writer)
	if err := encoder.Encode(payload); err != nil {
		t.Fatal(err)
	}
	if err := writer.finishRecord(); err != nil {
		t.Fatal(err)
	}
	got := hasher.Sum(nil)
	wantSum := sha256.Sum256(want)
	if !bytes.Equal(got, wantSum[:]) {
		t.Fatalf("streamed JSON hash %x differs from json.Marshal hash %x", got, wantSum)
	}
}

func TestJoinOrderStageHashWriterHandlesChunkBoundaries(t *testing.T) {
	payload := []byte("{\"alpha\":\"世界 & <M>\",\"numbers\":[1,2,3]}")
	encoded := append(append([]byte(nil), payload...), '\n')
	hasher := sha256.New()
	writer := &joinOrderStageHashWriter{target: hasher}
	chunks := [][]byte{
		encoded[:1],
		{},
		encoded[1:7],
		encoded[7 : len(encoded)-1],
		encoded[len(encoded)-1:],
	}
	for index, chunk := range chunks {
		written, err := writer.Write(chunk)
		if err != nil {
			t.Fatalf("write chunk %d: %v", index, err)
		}
		if written != len(chunk) {
			t.Fatalf("write chunk %d: wrote %d bytes, want %d", index, written, len(chunk))
		}
	}
	if err := writer.finishRecord(); err != nil {
		t.Fatal(err)
	}
	got := hasher.Sum(nil)
	want := sha256.Sum256(payload)
	if !bytes.Equal(got, want[:]) {
		t.Fatalf("chunked hash %x differs from payload hash %x", got, want)
	}
}

func TestJoinOrderStageFingerprintsMatchIndependentPrefixOracle(t *testing.T) {
	relations, predicates, plan, _ := accuracyFixture(t)
	// Exercise every statistics-bearing identity field, including unordered
	// histogram inputs and nested frequency maps.
	for i := range relations {
		key := []string{"a", "b", "c"}[i]
		relations[i].MaxKeyFrequency = map[string]uint64{key: uint64(i + 3)}
		relations[i].KeyFrequencyHistogram = map[string][]uint64{key: {9, 2, 5, uint64(i)}}
		relations[i].KeyFrequencyByValue = map[string]map[string]uint64{
			key: {"value-z": 3, "value-a": 1},
		}
	}
	predicates[0].ResidualSelectivityNumerator = 3
	predicates[0].ResidualSelectivityDenominator = 7
	predicates[0].ResidualKeyFrequencyByValue = map[string]uint64{"value-z": 2, "value-a": 1}
	fingerprints, err := joinOrderStageFingerprints(relations, predicates, plan.RelationOrder)
	if err != nil {
		t.Fatal(err)
	}
	if len(fingerprints) != len(plan.RelationOrder)-1 {
		t.Fatalf("got %d fingerprints, want %d", len(fingerprints), len(plan.RelationOrder)-1)
	}
	for stage := range fingerprints {
		want, fingerprintErr := joinOrderStageFingerprint(
			relations, predicates, plan.RelationOrder[:stage+2],
		)
		if fingerprintErr != nil {
			t.Fatalf("legacy stage %d fingerprint: %v", stage+1, fingerprintErr)
		}
		if fingerprints[stage] != want {
			t.Fatalf("stage %d batched fingerprint %q differs from oracle %q", stage+1, fingerprints[stage], want)
		}
	}
}

// TestJoinOrderStageFingerprintsMatchOracleAcrossRelationPermutations checks
// that batching preserves the legacy ordered-prefix semantics regardless of
// relation order and predicate input order.
func TestJoinOrderStageFingerprintsMatchOracleAcrossRelationPermutations(t *testing.T) {
	relations, predicates, _, _ := accuracyFixture(t)
	predicates = append(predicates,
		JoinOrderPredicate{LeftRelation: 0, RightRelation: 2, LeftKey: "a", RightKey: "c"},
		// A predicate whose endpoints are both at the first prefix position
		// exercises activation bucket zero.
		JoinOrderPredicate{LeftRelation: 0, RightRelation: 0, LeftKey: "a", RightKey: "a"},
	)
	orders := [][]int{
		{0, 1, 2}, {0, 2, 1}, {1, 0, 2},
		{1, 2, 0}, {2, 0, 1}, {2, 1, 0},
	}
	for _, order := range orders {
		for reverse := 0; reverse < 2; reverse++ {
			orderedPredicates := append([]JoinOrderPredicate(nil), predicates...)
			if reverse == 1 {
				for left, right := 0, len(orderedPredicates)-1; left < right; left, right = left+1, right-1 {
					orderedPredicates[left], orderedPredicates[right] = orderedPredicates[right], orderedPredicates[left]
				}
			}
			got, err := joinOrderStageFingerprints(relations, orderedPredicates, order)
			if err != nil {
				t.Fatalf("order %v reverse=%d: %v", order, reverse, err)
			}
			for stage := range got {
				want, oracleErr := joinOrderStageFingerprint(
					relations, orderedPredicates, order[:stage+2],
				)
				if oracleErr != nil {
					t.Fatalf("order %v stage %d: %v", order, stage, oracleErr)
				}
				if got[stage] != want {
					t.Fatalf("order %v reverse=%d stage %d: got %s want %s",
						order, reverse, stage, got[stage], want)
				}
			}
		}
	}
}


func TestJoinOrderStageFingerprintsMatchOracleAcrossGeneratedGraphs(t *testing.T) {
	rng := rand.New(rand.NewSource(1424))
	for trial := 0; trial < 100; trial++ {
		size := 2 + rng.Intn(8)
		relations := make([]JoinOrderRelation, size)
		order := rng.Perm(size)
		for i := range relations {
			key := fmt.Sprintf("k%d", i)
			relations[i] = JoinOrderRelation{
				Name: fmt.Sprintf("R%d", i),
				Rows: uint64(1000 + i),
				DistinctKeys: map[string]uint64{key: uint64(10 + i)},
			}
		}
		// A complete graph guarantees that every two-relation prefix has
		// at least one predicate, while shuffled input exercises stable
		// source-order preservation in the activation-index merge.
		predicates := make([]JoinOrderPredicate, 0, size*(size-1)/2+size)
		for left := 0; left < size; left++ {
			for right := left + 1; right < size; right++ {
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: left, RightRelation: right,
					LeftKey: fmt.Sprintf("k%d", left), RightKey: fmt.Sprintf("k%d", right),
				})
			}
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: left,
				LeftKey: fmt.Sprintf("k%d", left), RightKey: fmt.Sprintf("k%d", left),
			})
		}
		rng.Shuffle(len(predicates), func(i, j int) {
			predicates[i], predicates[j] = predicates[j], predicates[i]
		})
		got, err := joinOrderStageFingerprints(relations, predicates, order)
		if err != nil {
			t.Fatalf("trial %d order %v: %v", trial, order, err)
		}
		for stage := range got {
			want, oracleErr := joinOrderStageFingerprint(
				relations, predicates, order[:stage+2],
			)
			if oracleErr != nil {
				t.Fatalf("trial %d stage %d oracle: %v", trial, stage, oracleErr)
			}
			if got[stage] != want {
				t.Fatalf("trial %d order %v stage %d: got %s want %s",
					trial, order, stage, got[stage], want)
			}
		}
	}
}

func TestJoinOrderStageFingerprintsReturnEmptyForNoJoinPlan(t *testing.T) {
	relations, predicates, _, _ := accuracyFixture(t)
	for _, order := range [][]int{nil, {0}} {
		got, err := joinOrderStageFingerprints(relations, predicates, order)
		if err != nil {
			t.Fatalf("order %v: %v", order, err)
		}
		if len(got) != 0 {
			t.Fatalf("order %v returned fingerprints %v, want none", order, got)
		}
	}
}

func TestJoinOrderStageFingerprintsRejectInvalidOrder(t *testing.T) {
	relations, predicates, plan, _ := accuracyFixture(t)
	duplicate := append([]int(nil), plan.RelationOrder...)
	duplicate[len(duplicate)-1] = duplicate[0]
	if _, err := joinOrderStageFingerprints(relations, predicates, duplicate); err == nil {
		t.Fatal("duplicate relation order must be rejected")
	}
	outOfRange := append([]int(nil), plan.RelationOrder...)
	outOfRange[1] = len(relations)
	if _, err := joinOrderStageFingerprints(relations, predicates, outOfRange); err == nil {
		t.Fatal("out-of-range relation order must be rejected")
	}
}
