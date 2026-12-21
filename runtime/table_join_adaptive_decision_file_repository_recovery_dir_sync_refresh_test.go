package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRecoveryRefreshesAfterDirectorySyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-dir-sync-refresh.jsonl")
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	base := outcomeTestReport("dir-sync-base", "dir-sync-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("dir-sync-candidate", "dir-sync-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
	if err != nil {
		t.Fatal(err)
	}

	// Keep the recovery instance's in-memory index empty while another
	// repository commits a record and leaves an interrupted tail.
	recovery, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if history, err := recovery.Snapshot(record.WorkloadID); err != nil || len(history) != 0 {
		t.Fatalf("initial recovery snapshot=%+v, err=%v; want empty history", history, err)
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
	if err := os.WriteFile(path, append(append([]byte(nil), committed...), []byte("{\"interrupted\":")...), 0600); err != nil {
		t.Fatal(err)
	}

	dirSyncFailure := errors.New("injected recovery directory sync failure")
	recovery.recoverySyncDir = func(string) error { return dirSyncFailure }
	repaired, err := recovery.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, dirSyncFailure) {
		t.Fatalf("RecoverInterruptedAppend() = (%v, %v), want repaired=true and directory sync failure", repaired, err)
	}

	// The journal bytes have already been repaired and file-synced. Even
	// though directory durability is uncertain, this repository must not
	// continue serving its pre-recovery cached index.
	history, err := recovery.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("snapshot after directory sync failure=%+v, want committed record %+v", history, record)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(committed) {
		t.Fatalf("journal after directory sync failure=%q, want committed prefix %q", got, committed)
	}

	// Retrying recovery on the now well-formed journal must repeat the
	// directory durability barrier that failed on the first attempt.
	retryDirSyncCalls := 0
	recovery.recoverySyncDir = func(string) error {
		retryDirSyncCalls++
		return nil
	}
	repaired, err = recovery.RecoverInterruptedAppend()
	if err != nil {
		t.Fatalf("retry recovery: %v", err)
	}
	if repaired {
		t.Fatal("retry recovery reported a second repair for an already repaired journal")
	}
	if retryDirSyncCalls != 1 {
		t.Fatalf("retry directory sync calls=%d, want 1", retryDirSyncCalls)
	}
	history, err = recovery.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("history after idempotent recovery retry=%+v, want one committed record", history)
	}
}
