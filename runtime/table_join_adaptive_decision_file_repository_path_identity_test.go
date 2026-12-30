//go:build linux

package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryRefreshesAfterDeleteAndRecreate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "identity-recreated.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	original := makeAppendCloneFixture(t, "identity-original", 2)
	replacement := makeAppendCloneFixture(t, "identity-replacement", 2)
	if err := repository.Append(original[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	encoded, err := marshalJoinAdaptiveDecisionRecordsForPathIdentityTest([]JoinAdaptiveDecisionRecord{replacement[0]})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}

	// The old repository instance must not keep serving the deleted file's
	// cached index after the path is recreated with a different journal.
	oldHistory, err := repository.Snapshot(original[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(oldHistory) != 0 {
		t.Fatalf("old workload survived path recreation: %+v", oldHistory)
	}
	newHistory, err := repository.Snapshot(replacement[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(newHistory) != 1 || newHistory[0] != replacement[0] {
		t.Fatalf("replacement workload snapshot=%+v, want first replacement record", newHistory)
	}
	if err := repository.Append(replacement[1]); err != nil {
		t.Fatalf("append after path recreation: %v", err)
	}
	newHistory, err = repository.Snapshot(replacement[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(newHistory) != 2 || newHistory[1] != replacement[1] {
		t.Fatalf("post-recreation append history=%+v, want two replacement records", newHistory)
	}
}

func TestFileJoinAdaptiveDecisionRepositorySnapshotRejectsReplacedSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snapshot-symlink.jsonl")
	target := filepath.Join(dir, "snapshot-target.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "snapshot-symlink", 1)
	encoded, err := marshalJoinAdaptiveDecisionRecordsForPathIdentityTest(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := repository.Snapshot(records[0].WorkloadID); err == nil {
		t.Fatal("snapshot accepted a journal path replaced by a symlink")
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRecoveryAndCompactionRejectReplacedSymlink(t *testing.T) {
	for _, operation := range []string{"recovery", "compaction"} {
		t.Run(operation, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "journal.jsonl")
			target := filepath.Join(dir, "target.jsonl")
			repository, err := NewFileJoinAdaptiveDecisionRepository(path)
			if err != nil {
				t.Fatal(err)
			}
			records := makeAppendCloneFixture(t, "symlink-"+operation, 2)
			if err := repository.Append(records[0]); err != nil {
				t.Fatal(err)
			}
			encoded, err := marshalJoinAdaptiveDecisionRecordsForPathIdentityTest(records[:1])
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Skipf("symlink creation unavailable: %v", err)
			}
			before, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "recovery":
				if _, err := repository.RecoverInterruptedAppend(); err == nil {
					t.Fatal("recovery accepted a journal path replaced by a symlink")
				}
			case "compaction":
				if _, err := repository.Compact(1); err == nil {
					t.Fatal("compaction accepted a journal path replaced by a symlink")
				}
			}
			after, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Fatalf("%s modified symlink target", operation)
			}
		})
	}
}

func marshalJoinAdaptiveDecisionRecordsForPathIdentityTest(records []JoinAdaptiveDecisionRecord) ([]byte, error) {
	var contents []byte
	for _, record := range records {
		encoded, err := json.Marshal(record)
		if err != nil {
			return nil, err
		}
		contents = append(contents, encoded...)
		contents = append(contents, '\n')
	}
	return contents, nil
}
