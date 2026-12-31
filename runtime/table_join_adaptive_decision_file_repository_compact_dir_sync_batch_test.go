package runtime

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionAppendBatchRefreshesAfterCompactDirectorySyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compact-dir-sync-batch.jsonl")
	compactor, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	staleBatchWriter, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	now := time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC)
	records := make([]JoinAdaptiveDecisionRecord, 7)
	// The fixture needs a stable incumbent for every observation; a low win
	// threshold would promote the candidate mid-fixture and invalidate the
	// baseline passed by later iterations.
	for i := range records {
		base := outcomeTestReport("compact-dir-sync-base", fmt.Sprintf("base-%d", i), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("compact-dir-sync-candidate", fmt.Sprintf("candidate-%d", i), []int{2, 0, 1}, []uint64{80, 0})
		records[i], err = journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Minute), policy)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && (records[i].WorkloadID != records[0].WorkloadID || records[i].Sequence != records[i-1].Sequence+1) {
			t.Fatalf("invalid fixture sequence at %d: previous=%+v current=%+v", i, records[i-1], records[i])
		}
	}
	workloadID := records[0].WorkloadID
	if history, err := staleBatchWriter.Snapshot(workloadID); err != nil || len(history) != 0 {
		t.Fatalf("initial stale batch snapshot=%+v, err=%v; want empty history", history, err)
	}
	if err := compactor.AppendBatch(records[:5]); err != nil {
		t.Fatal(err)
	}

	directorySyncFailure := errors.New("injected compaction directory sync failure before batch append")
	compactor.compactionHooks.beforeDirectorySync = func() error { return directorySyncFailure }
	dropped, err := compactor.Compact(2)
	if !errors.Is(err, directorySyncFailure) {
		t.Fatalf("Compact() error=%v, want injected directory sync failure", err)
	}
	if dropped != 3 {
		t.Fatalf("Compact() dropped=%d, want 3", dropped)
	}

	// The rename has already replaced the journal with records 4 and 5.
	// The stale writer must reload that compacted suffix before validating
	// and committing records 6 and 7 as one batch.
	if err := staleBatchWriter.AppendBatch(records[5:]); err != nil {
		t.Fatalf("append batch from stale instance after compact directory-sync failure: %v", err)
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after compact and batch append: %v", err)
	}
	history, err := reopened.Snapshot(workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 4 {
		t.Fatalf("reopened history length=%d, want compacted suffix plus two appended records", len(history))
	}
	for i, record := range history {
		want := records[i+3]
		if record != want {
			t.Fatalf("history[%d]=%+v, want %+v", i, record, want)
		}
	}
}
