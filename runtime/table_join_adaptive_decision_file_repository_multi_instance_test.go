package runtime

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositoryRefreshesAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared-instances.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }

	now := time.Date(2026, 12, 10, 23, 55, 0, 0, time.UTC)
	workloadID := appendDecisionHistoryForCompactionTest(t, first, "shared", now, 3)

	// The second instance was opened before the first wrote anything. Its
	// Snapshot must refresh from disk rather than return its empty cached index.
	history, err := second.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 3 || history[2].Sequence != 3 {
		t.Fatalf("second instance snapshot=%+v, want three refreshed records", history)
	}

	if dropped, err := first.Compact(1); err != nil || dropped != 2 {
		t.Fatalf("first instance compact dropped=%d, err=%v", dropped, err)
	}
	history, err = second.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 1 || history[0].Sequence != 3 {
		t.Fatalf("second instance did not observe compacted file: %+v", history)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRejectsStaleConflictingAppendAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared-conflict.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }

	now := time.Date(2026, 12, 10, 23, 56, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	base := outcomeTestReport("shared-base", "shared-base-exec", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("shared-candidate", "shared-candidate-exec", []int{2, 0, 1}, []uint64{80, 0})
	record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
	if err != nil { t.Fatal(err) }
	if err := first.Append(record); err != nil { t.Fatal(err) }

	conflict := record
	conflict.Reason = "conflicting stale retry"
	if err := second.Append(conflict); err == nil {
		t.Fatal("expected stale second instance to detect conflicting sequence after refresh")
	}
	history, err := second.Snapshot(record.WorkloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 1 || history[0] != record {
		t.Fatalf("conflicting stale append mutated shared history: %+v", history)
	}
}
