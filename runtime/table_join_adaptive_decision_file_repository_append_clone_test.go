package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeAppendCloneFixture(t testing.TB, workloadID string, count int) []JoinAdaptiveDecisionRecord {
	t.Helper()
	if count <= 0 {
		return nil
	}
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: count + 1}
	base := outcomeTestReport("clone-base-"+workloadID, "base-"+workloadID+"-0", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("clone-candidate-"+workloadID, "candidate-"+workloadID+"-0", []int{2, 0, 1}, []uint64{80, 0})
	predicateID := joinAdaptiveCloneFixturePredicateID(workloadID)
	base.Stages[1].PredicateIndexes = []int{predicateID}
	candidate.Stages[1].PredicateIndexes = []int{predicateID}
	first, err := journal.Observe(base, candidate, now, policy)
	if err != nil {
		t.Fatalf("prepare first record: %v", err)
	}
	records := make([]JoinAdaptiveDecisionRecord, count)
	records[0] = first
	for i := 1; i < count; i++ {
		record := records[i-1]
		record.Sequence++
		record.ObservedAt = now.Add(time.Duration(i) * time.Second)
		record.CandidateExecutionID = fmt.Sprintf("candidate-%s-%d", workloadID, i)
		record.Comparison.CandidateExecutionID = record.CandidateExecutionID
		records[i] = record
	}
	return records
}

// joinAdaptiveCloneFixturePredicateID derives a stable predicate index from a
// fixture workload name. Deriving it from a single byte collapsed distinct
// fixture workloads onto one predicate set, which also collapsed their
// workload fingerprints and made the store treat independent fixtures as one
// ordered history.
func joinAdaptiveCloneFixturePredicateID(workloadID string) int {
	digest := fnv.New32a()
	_, _ = digest.Write([]byte(workloadID))
	return int(digest.Sum32()%1_000_000) + 1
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

	if target[0].WorkloadID == other[0].WorkloadID {
		t.Fatal("fixture workloads unexpectedly share a fingerprint")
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
	workloadID := records[0].WorkloadID
	store := &JoinAdaptiveDecisionStore{
		byWorkload: map[string][]JoinAdaptiveDecisionRecord{
			workloadID: records,
		},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneJoinAdaptiveDecisionStoreForAppend(store, workloadID)
	}
}

func BenchmarkFileJoinAdaptiveDecisionRepositoryAppend(b *testing.B) {
	records := makeAppendCloneFixture(b, "file-append-benchmark", b.N+1)
	path := filepath.Join(b.TempDir(), "append-benchmark.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		b.Fatal(err)
	}
	if err := repository.Append(records[0]); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 1; i < len(records); i++ {
		if err := repository.Append(records[i]); err != nil {
			b.Fatalf("append record %d: %v", i, err)
		}
	}
}

func BenchmarkFileJoinAdaptiveDecisionRepositorySnapshot(b *testing.B) {
	records := makeAppendCloneFixture(b, "snapshot-benchmark", 512)
	var contents bytes.Buffer
	for _, record := range records {
		encoded, err := json.Marshal(record)
		if err != nil {
			b.Fatal(err)
		}
		contents.Write(encoded)
		contents.WriteByte('\n')
	}
	path := filepath.Join(b.TempDir(), "snapshot-benchmark.jsonl")
	if err := os.WriteFile(path, contents.Bytes(), 0600); err != nil {
		b.Fatal(err)
	}
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		b.Fatal(err)
	}
	workloadID := records[0].WorkloadID
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := repository.Snapshot(workloadID); err != nil {
			b.Fatal(err)
		}
	}
}
