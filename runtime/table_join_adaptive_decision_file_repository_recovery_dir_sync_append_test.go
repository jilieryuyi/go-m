package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionAppendRefreshesAfterRecoveryDirectorySyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-dir-sync-append.jsonl")
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 4, 0, 0, 0, time.UTC)
	base := outcomeTestReport("dir-sync-append-base", "dir-sync-append-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("dir-sync-append-candidate", "dir-sync-append-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	first, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
	if err != nil {
		t.Fatal(err)
	}
	base.ExecutionID = "dir-sync-append-base-2"
	candidate.ExecutionID = "dir-sync-append-candidate-2"
	second, err := journal.Observe(base, candidate, now.Add(time.Minute), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
	if err != nil {
		t.Fatal(err)
	}
	if first.WorkloadID != second.WorkloadID || second.Sequence != first.Sequence+1 {
		t.Fatalf("fixture records are not consecutive: first=%+v second=%+v", first, second)
	}

	// Keep the appender's cached view at sequence zero while the recovery
	// instance repairs a torn tail after another writer committed sequence one.
	appender, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if history, err := appender.Snapshot(first.WorkloadID); err != nil || len(history) != 0 {
		t.Fatalf("initial appender snapshot=%+v, err=%v; want empty history", history, err)
	}
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Append(first); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	committed := append(append([]byte(nil), encoded...), '\n')
	if err := os.WriteFile(path, append(append([]byte(nil), committed...), []byte("{\"interrupted\":")...), 0600); err != nil {
		t.Fatal(err)
	}

	dirSyncFailure := errors.New("injected recovery directory sync failure before append")
	recovery := &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoverySyncDir: func(string) error { return dirSyncFailure },
	}
	repaired, err := recovery.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, dirSyncFailure) {
		t.Fatalf("RecoverInterruptedAppend() = (%v, %v), want repaired=true and directory sync failure", repaired, err)
	}

	// Append must refresh the stale index while holding the shared gate,
	// then validate sequence two against the recovered sequence-one prefix.
	if err := appender.Append(second); err != nil {
		t.Fatalf("append next sequence after recovery durability error: %v", err)
	}
	history, err := appender.Snapshot(first.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != first || history[1] != second {
		t.Fatalf("history after recovery error and append=%+v, want [%+v %+v]", history, first, second)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after recovery error and append: %v", err)
	}
	history, err = reopened.Snapshot(first.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != first || history[1] != second {
		t.Fatalf("durable history after reopen=%+v, want consecutive committed records", history)
	}
}
