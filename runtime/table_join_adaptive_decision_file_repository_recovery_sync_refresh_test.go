package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionSnapshotRefreshesAfterRecoverySyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-sync-failure-refresh.jsonl")
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC)
	base := outcomeTestReport("sync-refresh-base", "sync-refresh-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("sync-refresh-candidate", "sync-refresh-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
	if err != nil {
		t.Fatal(err)
	}

	// Prime an observer with the empty journal before another instance commits.
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if history, err := observer.Snapshot(record.WorkloadID); err != nil || len(history) != 0 {
		t.Fatalf("initial observer snapshot=%+v, err=%v; want empty history", history, err)
	}

	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Append(record); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	committed := append(append([]byte(nil), encoded...), '\n')
	torn := []byte("{\"interrupted\":")
	if err := os.WriteFile(path, append(append([]byte(nil), committed...), torn...), 0600); err != nil {
		t.Fatal(err)
	}

	syncFailure := errors.New("injected recovery file sync failure")
	recovery := &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoverySyncFile: func(*os.File) error { return syncFailure },
	}
	repaired, err := recovery.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, syncFailure) {
		t.Fatalf("RecoverInterruptedAppend() = (%v, %v), want repaired=true and sync failure", repaired, err)
	}

	// Recovery changed the journal before reporting the durability error.
	// A stale observer must discard its pre-recovery empty index and reload
	// the committed prefix rather than exposing stale or interrupted state.
	history, err := observer.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("snapshot after failed recovery sync=%+v, want committed record %+v", history, record)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(committed) {
		t.Fatalf("journal after recovery sync failure=%q, want committed prefix %q", got, committed)
	}
}
