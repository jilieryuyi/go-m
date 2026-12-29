package runtime

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositoryCompactPreservesSequenceAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "decisions.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }

	now := time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	var workloadID string
	for i := 0; i < 5; i++ {
		base := outcomeTestReport("base", fmtDecisionID("base", i), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("candidate", fmtDecisionID("candidate", i), []int{2, 0, 1}, []uint64{80, 0})
		record, err := journal.ObserveAndPersist(base, candidate, now.Add(time.Duration(i)*time.Minute), policy, repository)
		if err != nil { t.Fatal(err) }
		workloadID = record.WorkloadID
	}

	dropped, err := repository.Compact(2)
	if err != nil { t.Fatal(err) }
	if dropped != 3 { t.Fatalf("compacted records=%d, want 3", dropped) }
	history, err := repository.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 2 || history[0].Sequence != 4 || history[1].Sequence != 5 {
		t.Fatalf("compacted history = %+v, want sequence suffix [4,5]", history)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	restored := &JoinAdaptiveDecisionJournal{}
	if err := restored.RestoreFromRepository(reopened, workloadID); err != nil { t.Fatal(err) }
	base := outcomeTestReport("base", "base-after-compact", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("candidate", "candidate-after-compact", []int{2, 0, 1}, []uint64{80, 0})
	next, err := restored.ObserveAndPersist(base, candidate, now.Add(6*time.Minute), policy, reopened)
	if err != nil { t.Fatal(err) }
	if next.Sequence != 6 { t.Fatalf("next sequence=%d, want 6", next.Sequence) }
}

func TestFileJoinAdaptiveDecisionRepositoryCompactRejectsInvalidLimitWithoutMutation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "decisions.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	base := outcomeTestReport("base", "base", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("candidate", "candidate", []int{2, 0, 1}, []uint64{80, 0})
	if _, err := journal.ObserveAndPersist(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2}, repository); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if _, err := repository.Compact(0); err == nil { t.Fatal("expected zero limit to fail") }
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(after) != string(before) { t.Fatal("invalid compaction mutated file contents") }
}

func fmtDecisionID(prefix string, index int) string {
	return prefix + "-" + string(rune('a'+index))
}


func TestFileJoinAdaptiveDecisionRepositoryIndexesSurviveReloadAndCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "indexed-decisions.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "file-index-reload", 4)
	for _, record := range records {
		if err := repository.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	workloadID := records[0].WorkloadID
	if got := len(repository.store.workloadIndexes[workloadID].bySequence); got != 4 {
		t.Fatalf("live sequence index size=%d, want 4", got)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(reopened.store.workloadIndexes[workloadID].candidateExecutions); got != 4 {
		t.Fatalf("reloaded candidate index size=%d, want 4", got)
	}
	dropped, err := reopened.Compact(2)
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 2 {
		t.Fatalf("compacted records=%d, want 2", dropped)
	}
	index := reopened.store.workloadIndexes[workloadID]
	if index == nil || len(index.bySequence) != 2 || len(index.candidateExecutions) != 2 {
		t.Fatalf("compacted workload index = %+v, want two sequence and candidate entries", index)
	}

	next := records[len(records)-1]
	next.Sequence++
	next.ObservedAt = next.ObservedAt.Add(1)
	next.CandidateExecutionID = "file-index-after-compact"
	next.Comparison.CandidateExecutionID = next.CandidateExecutionID
	if err := reopened.Append(next); err != nil {
		t.Fatalf("append after compact: %v", err)
	}
	if got := len(reopened.store.workloadIndexes[workloadID].bySequence); got != 3 {
		t.Fatalf("post-compact sequence index size=%d, want 3", got)
	}
}
