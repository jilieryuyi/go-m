package runtime

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestFindJoinAdaptiveDecisionLastNewlineAcrossChunks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backward-scan.jsonl")
	contents := append(bytes.Repeat([]byte("x"), joinAdaptiveDecisionRecoveryScanChunkBytes-1), '\n')
	contents = append(contents, bytes.Repeat([]byte("y"), joinAdaptiveDecisionRecoveryScanChunkBytes+3)...)
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	got, err := findJoinAdaptiveDecisionLastNewline(file, int64(len(contents)))
	if err != nil {
		t.Fatal(err)
	}
	want := int64(joinAdaptiveDecisionRecoveryScanChunkBytes - 1)
	if got != want {
		t.Fatalf("last newline offset=%d, want %d", got, want)
	}
}

func TestFileJoinAdaptiveDecisionRecoveryRejectsOversizedTailWithoutMutation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized-recovery-tail.jsonl")
	tail := bytes.Repeat([]byte("x"), maxJoinAdaptiveDecisionRecordBytes+1)
	if err := os.WriteFile(path, tail, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	if repaired, err := repository.RecoverInterruptedAppend(); err == nil || repaired {
		t.Fatalf("oversized tail recovery=(%v, %v), want (false, error)", repaired, err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("oversized tail recovery mutated journal bytes")
	}
}
