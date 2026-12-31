//go:build linux

package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryRecoveryRefusesPathReplacementBeforeMutation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	detachedPath := filepath.Join(dir, "detached-before-recovery.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	original := makeAppendCloneFixture(t, "recovery-path-race-original", 1)
	if err := repository.Append(original[0]); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("{\"incomplete\":")); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	replacement := makeAppendCloneFixture(t, "recovery-path-race-replacement", 1)
	replacementBytes, err := marshalJoinAdaptiveDecisionRecordsForPathIdentityTest(replacement)
	if err != nil {
		t.Fatal(err)
	}
	repository.recoveryBeforeMutation = func(*os.File) error {
		if err := os.Rename(path, detachedPath); err != nil {
			return err
		}
		return os.WriteFile(path, replacementBytes, 0600)
	}
	if _, err := repository.RecoverInterruptedAppend(); err == nil {
		t.Fatal("recovery mutated a journal descriptor after its path was replaced")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(replacementBytes) {
		t.Fatalf("replacement journal changed: got %q, want %q", got, replacementBytes)
	}
	detached, err := os.ReadFile(detachedPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(detached) <= len(replacementBytes) {
		t.Fatal("detached original journal unexpectedly lost its incomplete tail")
	}

	history, err := repository.Snapshot(replacement[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != replacement[0] {
		t.Fatalf("snapshot after refused recovery=%+v, want replacement history", history)
	}
}
