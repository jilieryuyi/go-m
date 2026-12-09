package runtime

import (
	"fmt"
	"testing"
)

func TestJoinAdaptiveDecisionValidateAppendDoesNotMutateStore(t *testing.T) {
	target := makeAppendCloneFixture(t, "validate-target", 3)
	other := makeAppendCloneFixture(t, "validate-other", 2)
	store := &JoinAdaptiveDecisionStore{}
	for _, record := range target {
		if err := store.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	for _, record := range other {
		if err := store.Append(record); err != nil {
			t.Fatal(err)
		}
	}

	targetID := target[0].WorkloadID
	otherID := other[0].WorkloadID
	beforeTarget := store.byWorkload[targetID]
	beforeOther := store.byWorkload[otherID]
	next := target[len(target)-1]
	next.Sequence++
	next.ObservedAt = next.ObservedAt.Add(1)
	next.CandidateExecutionID = "validate-target-next"
	next.Comparison.CandidateExecutionID = next.CandidateExecutionID

	duplicate, err := store.validateAppend(next)
	if err != nil {
		t.Fatalf("validate next record: %v", err)
	}
	if duplicate {
		t.Fatal("new sequence was incorrectly classified as a duplicate")
	}
	if len(store.byWorkload[targetID]) != len(target) || len(store.byWorkload[otherID]) != len(other) {
		t.Fatal("validation mutated a workload history")
	}
	if &store.byWorkload[targetID][0] != &beforeTarget[0] || &store.byWorkload[otherID][0] != &beforeOther[0] {
		t.Fatal("validation replaced a published history backing array")
	}

	if err := store.Append(next); err != nil {
		t.Fatalf("append validated record: %v", err)
	}
	if len(store.byWorkload[targetID]) != len(target)+1 {
		t.Fatalf("target history length=%d, want %d", len(store.byWorkload[targetID]), len(target)+1)
	}
	if &store.byWorkload[otherID][0] != &beforeOther[0] {
		t.Fatal("append changed an unrelated workload history")
	}
}

func TestJoinAdaptiveDecisionValidateAppendRecognizesExactRetry(t *testing.T) {
	records := makeAppendCloneFixture(t, "validate-retry", 2)
	store := &JoinAdaptiveDecisionStore{}
	for _, record := range records {
		if err := store.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	duplicate, err := store.validateAppend(records[len(records)-1])
	if err != nil {
		t.Fatal(err)
	}
	if !duplicate {
		t.Fatal("exact retry was not recognized")
	}
	if len(store.byWorkload[records[0].WorkloadID]) != len(records) {
		t.Fatal("exact retry changed stored history")
	}
}

func TestJoinAdaptiveDecisionStoreMaintainsPerWorkloadIndexes(t *testing.T) {
	records := makeAppendCloneFixture(t, "indexed-store", 4)
	store := &JoinAdaptiveDecisionStore{}
	for _, record := range records {
		if err := store.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	workloadID := records[0].WorkloadID
	index := store.workloadIndexes[workloadID]
	if index == nil {
		t.Fatal("append did not create a workload index")
	}
	if len(index.bySequence) != len(records) || len(index.candidateExecutions) != len(records) {
		t.Fatalf("index sizes sequence=%d candidate=%d, want %d", len(index.bySequence), len(index.candidateExecutions), len(records))
	}

	duplicate := records[1]
	if _, err := store.validateAppend(duplicate); err != nil {
		t.Fatalf("indexed exact retry should be idempotent: %v", err)
	}
	conflict := duplicate
	conflict.Reason = "conflicting retry"
	if _, err := store.validateAppend(conflict); err == nil {
		t.Fatal("indexed sequence conflict was accepted")
	}
	candidateRepeat := records[len(records)-1]
	candidateRepeat.Sequence++
	candidateRepeat.ObservedAt = candidateRepeat.ObservedAt.Add(1)
	candidateRepeat.CandidateExecutionID = records[0].CandidateExecutionID
	candidateRepeat.CandidatePlanID = records[0].CandidatePlanID
	candidateRepeat.Comparison.CandidateExecutionID = candidateRepeat.CandidateExecutionID
	candidateRepeat.Comparison.CandidatePlanID = candidateRepeat.CandidatePlanID
	if _, err := store.validateAppend(candidateRepeat); err == nil {
		t.Fatal("indexed repeated candidate execution was accepted")
	}
}

func BenchmarkJoinAdaptiveDecisionValidateAppendHighCardinality(b *testing.B) {
	const workloadCount = 10000
	store := &JoinAdaptiveDecisionStore{
		byWorkload: make(map[string][]JoinAdaptiveDecisionRecord, workloadCount),
		workloadIndexes: make(map[string]*joinAdaptiveDecisionWorkloadIndex, workloadCount),
	}
	seed := makeAppendCloneFixture(b, "benchmark-seed", 1)[0]
	var target JoinAdaptiveDecisionRecord
	for i := 0; i < workloadCount; i++ {
		workloadID := fmt.Sprintf("benchmark-workload-%d", i)
		record := seed
		record.WorkloadID = workloadID
		store.byWorkload[workloadID] = []JoinAdaptiveDecisionRecord{record}
		store.workloadIndexes[workloadID] = newJoinAdaptiveDecisionWorkloadIndex([]JoinAdaptiveDecisionRecord{record})
		if i == workloadCount-1 {
			target = record
		}
	}
	target.Sequence++
	target.ObservedAt = target.ObservedAt.Add(1)
	target.CandidateExecutionID = "benchmark-next-candidate"
	target.Comparison.CandidateExecutionID = target.CandidateExecutionID
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := store.validateAppend(target); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJoinAdaptiveDecisionValidateAppendLongHistory(b *testing.B) {
	const historySize = 10000
	records := makeAppendCloneFixture(b, "benchmark-long-history", historySize)
	store := &JoinAdaptiveDecisionStore{
		byWorkload: map[string][]JoinAdaptiveDecisionRecord{records[0].WorkloadID: records},
		workloadIndexes: map[string]*joinAdaptiveDecisionWorkloadIndex{
			records[0].WorkloadID: newJoinAdaptiveDecisionWorkloadIndex(records),
		},
	}
	target := records[len(records)-1]
	target.Sequence++
	target.ObservedAt = target.ObservedAt.Add(1)
	target.CandidateExecutionID = "benchmark-long-history-next"
	target.Comparison.CandidateExecutionID = target.CandidateExecutionID
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := store.validateAppend(target); err != nil {
			b.Fatal(err)
		}
	}
}
