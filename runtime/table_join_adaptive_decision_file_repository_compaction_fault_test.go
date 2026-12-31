package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReplaceJoinAdaptiveDecisionFilePreRenameFailuresPreserveOriginal(t *testing.T) {
	for _, stage := range []string{"temp-sync", "rename"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "decisions.jsonl")
			original := []byte("old-journal\n")
			if err := os.WriteFile(path, original, 0600); err != nil { t.Fatal(err) }
			hooks := joinAdaptiveDecisionCompactionHooks{}
			failure := errors.New("injected " + stage + " failure")
			if stage == "temp-sync" { hooks.beforeTempSync = func() error { return failure } }
			if stage == "rename" { hooks.beforeRename = func() error { return failure } }
			replaced, err := replaceJoinAdaptiveDecisionFile(path, []byte("new-journal\n"), hooks)
			if err == nil { t.Fatal("expected injected failure") }
			if replaced { t.Fatal("reported replacement before rename") }
			got, readErr := os.ReadFile(path)
			if readErr != nil { t.Fatal(readErr) }
			if string(got) != string(original) { t.Fatalf("original journal changed: %q", got) }
			entries, readErr := os.ReadDir(dir)
			if readErr != nil { t.Fatal(readErr) }
			if len(entries) != 1 || entries[0].Name() != "decisions.jsonl" {
				t.Fatalf("temporary file leaked after failure: %+v", entries)
			}
		})
	}
}

func TestReplaceJoinAdaptiveDecisionFilePostRenameFailureReportsReplacement(t *testing.T) {
	for _, stage := range []string{"after-rename", "directory-sync"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "decisions.jsonl")
			if err := os.WriteFile(path, []byte("old-journal\n"), 0600); err != nil { t.Fatal(err) }
			failure := errors.New("injected " + stage + " failure")
			hooks := joinAdaptiveDecisionCompactionHooks{}
			if stage == "after-rename" { hooks.afterRename = func() error { return failure } }
			if stage == "directory-sync" { hooks.beforeDirectorySync = func() error { return failure } }
			replaced, err := replaceJoinAdaptiveDecisionFile(path, []byte("new-journal\n"), hooks)
			if err == nil { t.Fatal("expected injected post-rename failure") }
			if !replaced { t.Fatal("replacement state was not reported") }
			got, readErr := os.ReadFile(path)
			if readErr != nil { t.Fatal(readErr) }
			if string(got) != "new-journal\n" { t.Fatalf("visible journal=%q, want replacement", got) }
		})
	}
}

func TestReplaceJoinAdaptiveDecisionFileSuccessfulReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "decisions.jsonl")
	if err := os.WriteFile(path, []byte("old-journal\n"), 0600); err != nil { t.Fatal(err) }
	replaced, err := replaceJoinAdaptiveDecisionFile(path, []byte("new-journal\n"), joinAdaptiveDecisionCompactionHooks{})
	if err != nil { t.Fatal(err) }
	if !replaced { t.Fatal("successful rename did not report replacement") }
	got, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(got) != "new-journal\n" { t.Fatalf("journal=%q", got) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if hostEnforcesPosixFileModes() && info.Mode().Perm() != 0600 { t.Fatalf("permissions=%o, want 0600", info.Mode().Perm()) }
}


func TestFileJoinAdaptiveDecisionRepositoryStaleInstanceRefreshesAfterPostRenameCompactError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "post-rename-refresh.jsonl")
	compactor, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	staleWriter, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	now := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	records := make([]JoinAdaptiveDecisionRecord, 7)
	for i := range records {
		base := outcomeTestReport("post-rename-base", fmt.Sprintf("base-%d", i), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("post-rename-candidate", fmt.Sprintf("candidate-%d", i), []int{2, 0, 1}, []uint64{80, 0})
		records[i], err = journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Minute), policy)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && (records[i].WorkloadID != records[0].WorkloadID || records[i].Sequence != records[i-1].Sequence+1) {
			t.Fatalf("invalid record fixture at %d: previous=%+v current=%+v", i, records[i-1], records[i])
		}
		if i < 6 {
			if err := compactor.Append(records[i]); err != nil {
				t.Fatal(err)
			}
		}
	}

	renameFailure := errors.New("injected failure after journal rename")
	compactor.compactionHooks.afterRename = func() error { return renameFailure }
	dropped, err := compactor.Compact(3)
	if !errors.Is(err, renameFailure) {
		t.Fatalf("compact error=%v, want injected post-rename failure", err)
	}
	if dropped != 3 {
		t.Fatalf("dropped=%d, want 3 records after visible replacement", dropped)
	}

	// This repository still has the pre-compaction in-memory view. Append must
	// acquire the shared gate and reload the replacement before validating seq 7.
	if err := staleWriter.Append(records[6]); err != nil {
		t.Fatalf("append from stale instance after visible compaction: %v", err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 4 {
		t.Fatalf("reopened history length=%d, want compacted suffix 4 plus append", len(history))
	}
	for i, record := range history {
		want := records[i+3]
		if record != want {
			t.Fatalf("history[%d]=%+v, want %+v", i, record, want)
		}
	}
}
