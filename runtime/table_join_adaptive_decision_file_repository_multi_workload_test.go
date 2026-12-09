package runtime

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositoryCompactRetainsEachWorkloadIndependently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi-workload.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }

	now := time.Date(2026, 12, 10, 23, 30, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	workloads := []string{"alpha", "beta"}
	workloadIDs := make(map[string]string, len(workloads))
	for _, workload := range workloads {
		journal := &JoinAdaptiveDecisionJournal{}
		for i := 0; i < 3; i++ {
			base := outcomeTestReport("base-"+workload, fmtDecisionID("base-"+workload, i), []int{0, 1, 2}, []uint64{100, 0})
			candidate := outcomeTestReport("candidate-"+workload, fmtDecisionID("candidate-"+workload, i), []int{2, 0, 1}, []uint64{80, 0})
			record, err := journal.ObserveAndPersist(base, candidate, now.Add(time.Duration(i)*time.Minute), policy, repository)
			if err != nil { t.Fatalf("workload %s append %d: %v", workload, i, err) }
			workloadIDs[workload] = record.WorkloadID
		}
	}

	dropped, err := repository.Compact(1)
	if err != nil { t.Fatal(err) }
	if dropped != 4 { t.Fatalf("dropped=%d, want 4 across two workloads", dropped) }
	for _, workload := range workloads {
		history, err := repository.Snapshot(workloadIDs[workload])
		if err != nil { t.Fatal(err) }
		if len(history) != 1 || history[0].Sequence != 3 {
			t.Fatalf("workload %s retained history = %+v, want only sequence 3", workload, history)
		}
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	for _, workload := range workloads {
		journal := &JoinAdaptiveDecisionJournal{}
		if err := journal.RestoreFromRepository(reopened, workloadIDs[workload]); err != nil {
			t.Fatalf("restore workload %s: %v", workload, err)
		}
	}
}

func TestFileJoinAdaptiveDecisionRepositoryCompactNoopPreservesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "noop.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 10, 23, 45, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	base := outcomeTestReport("base", "base-noop", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("candidate", "candidate-noop", []int{2, 0, 1}, []uint64{80, 0})
	if _, err := journal.ObserveAndPersist(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2}, repository); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	dropped, err := repository.Compact(10)
	if err != nil { t.Fatal(err) }
	if dropped != 0 { t.Fatalf("no-op compaction dropped %d records", dropped) }
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(after) != string(before) { t.Fatal("no-op compaction rewrote the journal") }
}
