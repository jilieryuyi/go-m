package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionCompactStreamingPreRenameFailurePreservesStoreAndJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "streaming-compact-failure.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 10}
	now := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)
	records := make([]JoinAdaptiveDecisionRecord, 4)
	for i := range records {
		base := outcomeTestReport("stream-failure-base", fmt.Sprintf("base-%d", i), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("stream-failure-candidate", fmt.Sprintf("candidate-%d", i), []int{2, 0, 1}, []uint64{80, 0})
		records[i], err = journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Minute), policy)
		if err != nil {
			t.Fatal(err)
		}
		if err := repository.Append(records[i]); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("injected pre-rename temp sync failure")
	repository.compactionHooks.beforeTempSync = func() error { return injected }
	dropped, err := repository.Compact(1)
	if !errors.Is(err, injected) {
		t.Fatalf("compact error=%v, want injected sync error", err)
	}
	if dropped != 0 {
		t.Fatalf("dropped=%d, want 0 before replacement", dropped)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("failed streaming compaction changed the original journal")
	}
	history, err := repository.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("in-memory history length=%d, want %d after failed compaction", len(history), len(records))
	}
	for i := range records {
		if history[i] != records[i] {
			t.Fatalf("in-memory history[%d]=%+v, want %+v", i, history[i], records[i])
		}
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen original journal after failed compaction: %v", err)
	}
	restored, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored) != len(records) {
		t.Fatalf("reopened history length=%d, want %d", len(restored), len(records))
	}
}
