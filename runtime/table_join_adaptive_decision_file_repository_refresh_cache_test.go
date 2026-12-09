package runtime

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositorySkipsReloadWhenJournalUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unchanged-refresh.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 10}
	base := outcomeTestReport("cache-base", "cache-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("cache-candidate", "cache-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	record1, err := journal.Observe(base, candidate, now, policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Append(record1); err != nil {
		t.Fatal(err)
	}

	if _, err := first.Snapshot(record1.WorkloadID); err != nil {
		t.Fatal(err)
	}
	cachedStore := first.store
	if _, err := first.Snapshot(record1.WorkloadID); err != nil {
		t.Fatal(err)
	}
	if first.store != cachedStore {
		t.Fatal("unchanged journal triggered an unnecessary full index reload")
	}

	base.ExecutionID = "cache-base-2"
	candidate.ExecutionID = "cache-candidate-2"
	record2, err := journal.Observe(base, candidate, now.Add(time.Minute), policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Append(record2); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Snapshot(record1.WorkloadID); err != nil {
		t.Fatal(err)
	}
	if first.store == cachedStore {
		t.Fatal("external append did not invalidate cached index")
	}
	history, err := first.Snapshot(record1.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != record1 || history[1] != record2 {
		t.Fatalf("refreshed history=%+v, want both records", history)
	}

	_ = fmt.Sprintf("%s", record1.WorkloadID)
}
