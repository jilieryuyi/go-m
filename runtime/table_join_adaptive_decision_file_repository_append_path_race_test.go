//go:build linux

package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryAppendRejectsPathReplacementAfterOpen(t *testing.T) {
	for _, operation := range []string{"append", "append-batch"} {
		t.Run(operation, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "journal.jsonl")
			detachedPath := filepath.Join(dir, "detached.jsonl")
			repository, err := NewFileJoinAdaptiveDecisionRepository(path)
			if err != nil {
				t.Fatal(err)
			}

			toAppend := makeAppendCloneFixture(t, "append-race-original", 2)
			replacement := makeAppendCloneFixture(t, "append-race-replacement", 1)
			replacementBytes, err := marshalJoinAdaptiveDecisionRecordsForPathIdentityTest(replacement)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}

			repository.appendJournalBytes = func(file joinAdaptiveDecisionAppendFile, encoded []byte) (os.FileInfo, error) {
				if err := os.Rename(path, detachedPath); err != nil {
					return nil, err
				}
				if err := os.WriteFile(path, replacementBytes, 0600); err != nil {
					return nil, err
				}
				return appendJoinAdaptiveDecisionBytesWithInfo(file, encoded)
			}

			switch operation {
			case "append":
				err = repository.Append(toAppend[0])
			case "append-batch":
				err = repository.AppendBatch(toAppend)
			}
			if err == nil {
				t.Fatal("append reported success after the journal path was replaced during the descriptor write")
			}

			gotReplacement, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(gotReplacement) != string(replacementBytes) {
				t.Fatalf("replacement journal was modified: got %q, want %q", gotReplacement, replacementBytes)
			}
			detached, readErr := os.ReadFile(detachedPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(detached) == 0 {
				t.Fatal("fixture did not append to the already-open detached inode")
			}

			// A subsequent operation must discard the detached inode's cached
			// index and load only the file currently named by the journal path.
			history, snapshotErr := repository.Snapshot(replacement[0].WorkloadID)
			if snapshotErr != nil {
				t.Fatal(snapshotErr)
			}
			if len(history) != 1 || history[0] != replacement[0] {
				t.Fatalf("snapshot after path race=%+v, want replacement history", history)
			}
		})
	}
}
