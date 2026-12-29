package runtime

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionCompactDirectorySyncFailureKeepsVisibleState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "directory-sync-failure.jsonl")
	compactor, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	staleWriter, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	now := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)
	records := make([]JoinAdaptiveDecisionRecord, 5)
	for i := range records {
		base := outcomeTestReport("directory-sync-base", fmt.Sprintf("base-%d", i), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("directory-sync-candidate", fmt.Sprintf("candidate-%d", i), []int{2, 0, 1}, []uint64{80, 0})
		records[i], err = journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Minute), policy)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && records[i].Sequence != records[i-1].Sequence+1 {
			t.Fatalf("fixture sequence[%d]=%d, previous=%d", i, records[i].Sequence, records[i-1].Sequence)
		}
		if i < 4 {
			if err := compactor.Append(records[i]); err != nil {
				t.Fatal(err)
			}
		}
	}

	injected := errors.New("injected directory sync failure")
	compactor.compactionHooks.beforeDirectorySync = func() error { return injected }
	dropped, err := compactor.Compact(1)
	if !errors.Is(err, injected) {
		t.Fatalf("compact error=%v, want directory sync failure", err)
	}
	if dropped != 3 {
		t.Fatalf("dropped=%d, want 3 after visible rename", dropped)
	}

	history, err := compactor.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != records[3] {
		t.Fatalf("compactor in-memory history=%+v, want retained sequence %d", history, records[3].Sequence)
	}

	// The second instance predates the rename. Its append must refresh from
	// the visible compacted journal before checking the next sequence.
	if err := staleWriter.Append(records[4]); err != nil {
		t.Fatalf("append from stale instance after directory sync error: %v", err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after visible rename and directory sync error: %v", err)
	}
	restored, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored) != 2 || restored[0] != records[3] || restored[1] != records[4] {
		t.Fatalf("reopened history=%+v, want sequences [%d,%d]", restored, records[3].Sequence, records[4].Sequence)
	}
}
