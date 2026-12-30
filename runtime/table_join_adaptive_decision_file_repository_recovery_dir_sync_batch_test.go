package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionAppendBatchRefreshesAfterRecoveryDirectorySyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-dir-sync-batch.jsonl")
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 5, 0, 0, 0, time.UTC)
	records := make([]JoinAdaptiveDecisionRecord, 3)
	for i := range records {
		base := outcomeTestReport("dir-sync-batch-base", "dir-sync-batch-base-"+string(rune('1'+i)), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("dir-sync-batch-candidate", "dir-sync-batch-candidate-"+string(rune('1'+i)), []int{2, 0, 1}, []uint64{80, 0})
		record, err := journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Minute), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 4})
		if err != nil {
			t.Fatal(err)
		}
		records[i] = record
		if i > 0 && (record.WorkloadID != records[0].WorkloadID || record.Sequence != records[i-1].Sequence+1) {
			t.Fatalf("fixture records are not consecutive at %d: %+v", i, records)
		}
	}

	staleBatchWriter, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if history, err := staleBatchWriter.Snapshot(records[0].WorkloadID); err != nil || len(history) != 0 {
		t.Fatalf("initial stale snapshot=%+v, err=%v; want empty history", history, err)
	}
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(records[0])
	if err != nil {
		t.Fatal(err)
	}
	committed := append(append([]byte(nil), encoded...), '\n')
	torn := append(append([]byte(nil), committed...), []byte("{\"incomplete\":")...)
	if err := os.WriteFile(path, torn, 0600); err != nil {
		t.Fatal(err)
	}

	dirSyncFailure := errors.New("injected recovery directory sync failure before batch append")
	recovery := &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoverySyncDir: func(string) error { return dirSyncFailure },
	}
	repaired, err := recovery.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, dirSyncFailure) {
		t.Fatalf("RecoverInterruptedAppend() = (%v, %v), want repaired=true and directory sync failure", repaired, err)
	}

	if err := staleBatchWriter.AppendBatch(records[1:]); err != nil {
		t.Fatalf("append consecutive batch after recovery durability error: %v", err)
	}
	history, err := staleBatchWriter.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("batch history length=%d, want %d: %+v", len(history), len(records), history)
	}
	for i := range records {
		if history[i] != records[i] {
			t.Fatalf("history[%d]=%+v, want %+v", i, history[i], records[i])
		}
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after recovery and batch append: %v", err)
	}
	history, err = reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	for i := range records {
		if i >= len(history) || history[i] != records[i] {
			t.Fatalf("reopened history=%+v, want records %+v", history, records)
		}
	}
}
