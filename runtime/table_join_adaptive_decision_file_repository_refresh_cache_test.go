package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositorySkipsReloadWhenJournalUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unchanged-refresh.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 10}
	base := outcomeTestReport("cache-base", "cache-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("cache-candidate", "cache-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	record1, err := journal.Observe(base, candidate, now, policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Append(record1); err != nil {
		t.Fatal(err)
	}

	if _, err := first.Snapshot(record1.WorkloadID); err != nil {
		t.Fatal(err)
	}
	cachedStore := first.store
	if _, err := first.Snapshot(record1.WorkloadID); err != nil {
		t.Fatal(err)
	}
	if first.store != cachedStore {
		t.Fatal("unchanged journal triggered an unnecessary full index reload")
	}

	base.ExecutionID = "cache-base-2"
	candidate.ExecutionID = "cache-candidate-2"
	record2, err := journal.Observe(base, candidate, now.Add(time.Minute), policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Append(record2); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Snapshot(record1.WorkloadID); err != nil {
		t.Fatal(err)
	}
	if first.store == cachedStore {
		t.Fatal("external append did not invalidate cached index")
	}
	history, err := first.Snapshot(record1.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != record1 || history[1] != record2 {
		t.Fatalf("refreshed history=%+v, want both records", history)
	}

}

func TestFileJoinAdaptiveDecisionRepositoryDetectsSameStampAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "same-stamp-replacement.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	base := outcomeTestReport("replace-base", "replace-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("replace-candidate", "replace-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Append(record); err != nil {
		t.Fatal(err)
	}
	var oldInfo os.FileInfo
	// os.Stat on Windows defers file-ID resolution until os.SameFile runs and
	// then resolves it by path, so a pre-replacement FileInfo would silently
	// follow the replacement. Stat the open handle instead, which captures the
	// identity eagerly; the handle is closed so the rename is not share-locked.
	func() {
		handle, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		oldInfo, err = handle.Stat()
		closeErr := handle.Close()
		if err != nil {
			t.Fatal(err)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
	}()

	replacement := record
	replacement.CandidateExecutionID = "replace-candidate-X"
	replacement.Comparison.CandidateExecutionID = replacement.CandidateExecutionID
	encoded, err := json.Marshal(replacement)
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	tempPath := path + ".replacement"
	if err := os.WriteFile(tempPath, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tempPath, oldInfo.ModTime(), oldInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	// Keep the original file alive under a different name: Windows may reuse a
	// recently freed file ID, which would make the replacement look identical.
	backupPath := path + ".original"
	if err := os.Rename(path, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		t.Fatal(err)
	}
	newInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if oldInfo.Size() != newInfo.Size() || !oldInfo.ModTime().Equal(newInfo.ModTime()) {
		t.Fatalf("fixture did not preserve size/modtime: old=(%d,%v) new=(%d,%v)", oldInfo.Size(), oldInfo.ModTime(), newInfo.Size(), newInfo.ModTime())
	}
	if os.SameFile(oldInfo, newInfo) {
		t.Fatal("fixture replacement unexpectedly retained file identity")
	}

	history, err := repository.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != replacement {
		t.Fatalf("snapshot after same-stamp replacement=%+v, want replacement record", history)
	}
}
