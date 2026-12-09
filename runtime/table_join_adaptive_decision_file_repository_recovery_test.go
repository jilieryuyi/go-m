package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeJoinAdaptiveDecisionJournalLine(t *testing.T) ([]byte, JoinAdaptiveDecisionRecord) {
	t.Helper()
	now := time.Date(2026, 12, 10, 23, 50, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	base := outcomeTestReport("tail-base", "tail-base-exec", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("tail-candidate", "tail-candidate-exec", []int{2, 0, 1}, []uint64{80, 0})
	record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
	if err != nil { t.Fatal(err) }
	encoded, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	return encoded, record
}

func TestFileJoinAdaptiveDecisionRepositoryRejectsValidJSONWithoutFinalNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-terminator.jsonl")
	encoded, _ := makeJoinAdaptiveDecisionJournalLine(t)
	if err := os.WriteFile(path, encoded, 0600); err != nil { t.Fatal(err) }
	if _, err := NewFileJoinAdaptiveDecisionRepository(path); err == nil {
		t.Fatal("expected valid JSON without JSONL terminator to fail closed")
	}
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(after) != string(encoded) { t.Fatal("opening unterminated journal modified its bytes") }
}

func TestFileJoinAdaptiveDecisionRepositoryReopensVisibleJournalAfterPostRenameFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "post-rename-recovery.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	contents := append(append([]byte(nil), encoded...), '\n')
	failure := errors.New("injected post-rename failure")
	replaced, err := replaceJoinAdaptiveDecisionFile(path, contents, joinAdaptiveDecisionCompactionHooks{
		afterRename: func() error { return failure },
	})
	if err == nil { t.Fatal("expected injected post-rename error") }
	if !replaced { t.Fatal("expected journal to have been replaced") }

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatalf("reopen visible replacement: %v", err) }
	history, err := reopened.Snapshot(record.WorkloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 1 || history[0] != record {
		t.Fatalf("recovered history=%+v, want single replacement record %+v", history, record)
	}
}
