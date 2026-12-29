package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRecoveryFailedRollbackRefreshesAllRepositoryCaches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-rollback-cache-refresh.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)

	recovery, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, repository := range map[string]*FileJoinAdaptiveDecisionRepository{
		"recovery": recovery,
		"observer": observer,
	} {
		history, err := repository.Snapshot(record.WorkloadID)
		if err != nil || len(history) != 0 {
			t.Fatalf("%s initial snapshot=%+v, err=%v; want empty", name, history, err)
		}
	}

	// Simulate a complete valid record whose JSONL terminator is missing.
	// Recovery writes the terminator, reports a write failure, and then cannot
	// roll back the byte. The on-disk file is now a complete valid JSONL row.
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	writeFailure := errors.New("injected terminator write failure")
	rollbackFailure := errors.New("injected terminator rollback failure")
	recovery.recoveryWrite = func(file *os.File, data []byte) (int, error) {
		if len(data) != 1 || data[0] != '\n' {
			t.Fatalf("unexpected recovery write payload %q", data)
		}
		if _, err := file.Seek(0, 2); err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(data); err != nil {
			t.Fatal(err)
		}
		return 1, writeFailure
	}
	recovery.recoveryTruncate = func(*os.File, int64) error {
		return rollbackFailure
	}
	repaired, err := recovery.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, writeFailure) || !errors.Is(err, rollbackFailure) {
		t.Fatalf("recovery=(%v, %v), want mutation plus write and rollback errors", repaired, err)
	}

	// Both the recovering instance and an independent observer must detect
	// the changed file metadata and reload the now-terminated record.
	for name, repository := range map[string]*FileJoinAdaptiveDecisionRepository{
		"recovery": recovery,
		"observer": observer,
	} {
		history, err := repository.Snapshot(record.WorkloadID)
		if err != nil {
			t.Fatalf("%s snapshot after failed rollback: %v", name, err)
		}
		if len(history) != 1 || history[0] != record {
			t.Fatalf("%s snapshot after failed rollback=%+v, want the one terminated record", name, history)
		}
	}
}


func TestFileJoinAdaptiveDecisionRecoveryTruncateFailureDoesNotServeStaleCaches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-truncate-cache-fail-closed.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	recovery, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recovery.Snapshot(record.WorkloadID); err != nil {
		t.Fatal(err)
	}
	if _, err := observer.Snapshot(record.WorkloadID); err != nil {
		t.Fatal(err)
	}

	original := append(append([]byte(nil), encoded...), '\n')
	original = append(original, []byte("{\"unfinished\":")...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	truncateFailure := errors.New("injected malformed-tail truncate failure")
	recovery.recoveryTruncate = func(*os.File, int64) error { return truncateFailure }
	repaired, err := recovery.RecoverInterruptedAppend()
	if repaired || !errors.Is(err, truncateFailure) {
		t.Fatalf("recovery=(%v, %v), want no mutation and truncate failure", repaired, err)
	}

	for name, repository := range map[string]*FileJoinAdaptiveDecisionRepository{
		"recovery": recovery,
		"observer": observer,
	} {
		if history, err := repository.Snapshot(record.WorkloadID); err == nil {
			t.Fatalf("%s returned stale history %+v despite malformed on-disk tail", name, history)
		}
	}
}


func TestFileJoinAdaptiveDecisionAppendRejectsJournalAfterRecoveryRollbackFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-rollback-append-reject.jsonl")
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 1, 20, 0, 0, time.UTC)
	base := outcomeTestReport("rollback-append-base", "rollback-append-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("rollback-append-candidate", "rollback-append-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	first, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
	if err != nil {
		t.Fatal(err)
	}
	base.ExecutionID = "rollback-append-base-2"
	candidate.ExecutionID = "rollback-append-candidate-2"
	second, err := journal.Observe(base, candidate, now.Add(time.Minute), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
	if err != nil {
		t.Fatal(err)
	}

	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(first); err != nil {
		t.Fatal(err)
	}
	// Keep an independently cached instance alive before introducing the torn tail.
	appender, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("{\"interrupted\":")); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	rollbackFailure := errors.New("injected recovery tail truncate failure")
	recovery, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err == nil {
		t.Fatal("opening repository over an unterminated journal should fail validation")
	}
	// Recovery itself can operate on a repository whose initial cache was not
	// loaded; inject the failed truncate into that instance.
	recovery = &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoveryTruncate: func(*os.File, int64) error { return rollbackFailure },
	}
	repaired, err := recovery.RecoverInterruptedAppend()
	if repaired || !errors.Is(err, rollbackFailure) {
		t.Fatalf("recovery=(%v, %v), want unchanged malformed tail and truncate error", repaired, err)
	}

	if err := appender.Append(second); err == nil {
		t.Fatal("Append accepted a journal whose interrupted tail could not be truncated")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("rejected append modified malformed journal: before=%q after=%q", before, after)
	}
	if _, err := appender.Snapshot(first.WorkloadID); err == nil {
		t.Fatal("Snapshot served history from a journal with an unterminated tail")
	}
}


func TestFileJoinAdaptiveDecisionAppendBatchRejectsJournalAfterRecoveryTruncateFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-rollback-batch-reject.jsonl")
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 1, 30, 0, 0, time.UTC)
	base := outcomeTestReport("rollback-batch-base", "rollback-batch-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("rollback-batch-candidate", "rollback-batch-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	first, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 4})
	if err != nil {
		t.Fatal(err)
	}
	base.ExecutionID = "rollback-batch-base-2"
	candidate.ExecutionID = "rollback-batch-candidate-2"
	second, err := journal.Observe(base, candidate, now.Add(time.Minute), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 4})
	if err != nil {
		t.Fatal(err)
	}
	base.ExecutionID = "rollback-batch-base-3"
	candidate.ExecutionID = "rollback-batch-candidate-3"
	third, err := journal.Observe(base, candidate, now.Add(2*time.Minute), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 4})
	if err != nil {
		t.Fatal(err)
	}

	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(first); err != nil {
		t.Fatal(err)
	}
	appender, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("{\"interrupted\":")); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	rollbackFailure := errors.New("injected recovery batch truncate failure")
	recovery := &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoveryTruncate: func(*os.File, int64) error { return rollbackFailure },
	}
	repaired, err := recovery.RecoverInterruptedAppend()
	if repaired || !errors.Is(err, rollbackFailure) {
		t.Fatalf("recovery=(%v, %v), want unchanged malformed tail and truncate error", repaired, err)
	}

	if err := appender.AppendBatch([]JoinAdaptiveDecisionRecord{second, third}); err == nil {
		t.Fatal("AppendBatch accepted a journal whose interrupted tail could not be truncated")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("rejected batch append modified malformed journal: before=%q after=%q", before, after)
	}
	if _, err := appender.Snapshot(first.WorkloadID); err == nil {
		t.Fatal("Snapshot served cached history after rejected batch append against malformed journal")
	}
}
