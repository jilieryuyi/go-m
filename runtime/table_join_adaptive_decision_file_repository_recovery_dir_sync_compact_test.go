package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionCompactRefreshesAfterRecoveryDirectorySyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-dir-sync-compact.jsonl")
	staleCompactor, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "recovery-dir-sync-compact", 3)
	workloadID := records[0].WorkloadID
	if history, err := staleCompactor.Snapshot(workloadID); err != nil || len(history) != 0 {
		t.Fatalf("initial compactor snapshot=%+v, err=%v; want empty history", history, err)
	}

	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AppendBatch(records); err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	torn := append(append([]byte(nil), committed...), []byte("{\"interrupted\":")...)
	if err := os.WriteFile(path, torn, 0600); err != nil {
		t.Fatal(err)
	}

	dirSyncFailure := errors.New("injected recovery directory sync failure before compaction")
	recovery := &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoverySyncDir: func(string) error { return dirSyncFailure },
	}
	repaired, err := recovery.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, dirSyncFailure) {
		t.Fatalf("RecoverInterruptedAppend() = (%v, %v), want repaired=true and directory sync failure", repaired, err)
	}

	// Compact must refresh the stale instance after recovery's visible repair,
	// then retain the newest committed record rather than compacting an empty cache.
	dropped, err := staleCompactor.Compact(1)
	if err != nil {
		t.Fatalf("compact stale instance after recovery directory-sync failure: %v", err)
	}
	if dropped != 2 {
		t.Fatalf("compact dropped %d records, want 2", dropped)
	}
	history, err := staleCompactor.Snapshot(workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != records[2] {
		t.Fatalf("compacted history=%+v, want only newest record %+v", history, records[2])
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after recovery and compaction: %v", err)
	}
	history, err = reopened.Snapshot(workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != records[2] {
		t.Fatalf("reopened compacted history=%+v, want only newest record %+v", history, records[2])
	}
}
