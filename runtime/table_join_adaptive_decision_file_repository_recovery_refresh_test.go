package runtime

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRecoveryRefreshesCleanStaleInstance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clean-stale-recovery.jsonl")
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	recovery, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 10, 23, 58, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	base := outcomeTestReport("recovery-refresh-base", "recovery-refresh-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("recovery-refresh-candidate", "recovery-refresh-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Append(record); err != nil {
		t.Fatal(err)
	}

	// Recovery is also a synchronization point when there is no torn tail.
	// The instance opened before Append must not retain its old empty index.
	repaired, err := recovery.RecoverInterruptedAppend()
	if err != nil {
		t.Fatal(err)
	}
	if repaired {
		t.Fatal("clean journal recovery unexpectedly reported a repair")
	}
	history, err := recovery.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("recovery left stale in-memory history: got %+v, want %+v", history, []JoinAdaptiveDecisionRecord{record})
	}
}
