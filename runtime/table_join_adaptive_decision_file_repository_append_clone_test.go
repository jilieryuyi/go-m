package runtime

import (
	"fmt"
	"testing"
	"time"
)

func makeAppendCloneFixture(t testing.TB, workloadID string, count int) []JoinAdaptiveDecisionRecord {
	t.Helper()
	journal := &JoinAdaptiveDecisionJournal{}
	records := make([]JoinAdaptiveDecisionRecord, 0, count)
	now := time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: count + 1}
	for i := 0; i < count; i++ {
		base := outcomeTestReport("clone-base-"+workloadID, fmt.Sprintf("base-%s-%d", workloadID, i), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("clone-candidate-"+workloadID, fmt.Sprintf("candidate-%s-%d", workloadID, i), []int{2, 0, 1}, []uint64{80, 0})
		record, err := journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Second), policy)
		if err != nil {
			t.Fatalf("prepare record %d: %v", i, err)
		}
		records = append(records, record)
	}
	return records
}

func TestCloneJoinAdaptiveDecisionStoreForAppendCopiesOnlyTargetHistory(t *testing.T) {
	target := makeAppendCloneFixture(t, "target", 3)
	other := makeAppendCloneFixture(t, "other", 3)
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

	clone := cloneJoinAdaptiveDecisionStoreForAppend(store, target[0].WorkloadID)
	if &clone.byWorkload[target[0].WorkloadID][0] == &store.byWorkload[target[0].WorkloadID][0] {
		t.Fatal("target workload history shares its backing array")
	}
	if &clone.byWorkload[other[0].WorkloadID][0] != &store.byWorkload[other[0].WorkloadID][0] {
		t.Fatal("unmodified workload history was unnecessarily copied")
	}

	next := target[len(target)-1]
	next.Sequence++
	next.ObservedAt = next.ObservedAt.Add(time.Second)
	next.Comparison.CandidateExecutionID = "target-next-candidate"
	next.CandidateExecutionID = "target-next-candidate"
	next.Comparison.BaselineExecutionID = next.IncumbentExecutionID
	next.Reason = next.Reason
	if err := clone.Append(next); err != nil {
		t.Fatalf("append to detached target history: %v", err)
	}
	if len(store.byWorkload[target[0].WorkloadID]) != len(target) {
		t.Fatal("append mutated the previously published store")
	}
	if len(clone.byWorkload[target[0].WorkloadID]) != len(target)+1 {
		t.Fatalf("cloned target history length=%d, want %d", len(clone.byWorkload[target[0].WorkloadID]), len(target)+1)
	}
}

func BenchmarkCloneJoinAdaptiveDecisionStoreForAppend(b *testing.B) {
	const historySize = 10000
	records := makeAppendCloneFixture(b, "benchmark", historySize)
	store := &JoinAdaptiveDecisionStore{}
	for _, record := range records {
		if err := store.Append(record); err != nil {
			b.Fatal(err)
		}
	}
	workloadID := records[0].WorkloadID
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneJoinAdaptiveDecisionStoreForAppend(store, workloadID)
	}
}
