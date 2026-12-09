package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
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
