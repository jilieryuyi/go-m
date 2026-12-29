//go:build linux

package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryCompactionRefusesPathReplacementBeforeRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	detachedPath := filepath.Join(dir, "detached-before-compact.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "compact-path-race-original", 3)
	for _, record := range records {
		if err := repository.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	replacement := makeAppendCloneFixture(t, "compact-path-race-replacement", 1)
	replacementBytes, err := marshalJoinAdaptiveDecisionRecordsForPathIdentityTest(replacement)
	if err != nil {
		t.Fatal(err)
	}

	repository.compactionHooks.beforeRename = func() error {
		if err := os.Rename(path, detachedPath); err != nil {
			return err
		}
		return os.WriteFile(path, replacementBytes, 0600)
	}
	if _, err := repository.Compact(1); err == nil {
		t.Fatal("compaction replaced a journal path that changed before rename")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(replacementBytes) {
		t.Fatalf("replacement journal overwritten: got %q, want %q", got, replacementBytes)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("unexpected files after refused compaction: %+v", entries)
	}

	history, err := repository.Snapshot(replacement[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != replacement[0] {
		t.Fatalf("snapshot after refused compaction=%+v, want replacement history", history)
	}
}
