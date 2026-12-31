package runtime

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTaskResultStoresListByRunDeterministically(t *testing.T) {
	now := time.Unix(100, 0).UTC()
	makeLease := func(runID, node, worker string, token uint64) TableIncrementalTaskLease {
		return TableIncrementalTaskLease{RunID: runID, PlanNodeID: node, WorkerID: worker, Token: token, ExpiresAt: now.Add(time.Hour)}
	}
	stores := map[string]TableIncrementalTaskResultStore{
		"memory": NewMemoryTableIncrementalTaskResultStore(),
		"file": func() TableIncrementalTaskResultStore {
			s, err := NewFileTableIncrementalTaskResultStore(t.TempDir())
			if err != nil { t.Fatal(err) }
			return s
		}(),
	}
	for name, store := range stores {
		t.Run(name, func(t *testing.T) {
			for _, item := range []struct{ node, key string }{{"z", "key-z"}, {"a", "key-a"}, {"other", "key-other"}} {
				lease := makeLease("run-1", item.node, "worker", 1)
				if _, _, err := store.Begin(lease, item.key, now); err != nil { t.Fatal(err) }
				if _, err := store.Commit(lease, item.key, []byte(item.node), now); err != nil { t.Fatal(err) }
			}
			lease := makeLease("run-2", "elsewhere", "worker", 1)
			if _, _, err := store.Begin(lease, "other-run", now); err != nil { t.Fatal(err) }
			got, err := store.(TableIncrementalTaskResultLister).ListByRun("run-1")
			if err != nil { t.Fatal(err) }
			if len(got) != 3 || got[0].IdempotencyKey != "key-a" || got[1].IdempotencyKey != "key-other" || got[2].IdempotencyKey != "key-z" {
				t.Fatalf("ListByRun returned unexpected order/content: %#v", got)
			}
			got[0].Result[0] = 'X'
			again, err := store.(TableIncrementalTaskResultLister).ListByRun("run-1")
			if err != nil { t.Fatal(err) }
			if string(again[0].Result) != "a" { t.Fatal("ListByRun leaked result byte slice") }
		})
	}
}

func TestFileTaskResultListByRunFailsClosedOnCorruptRecord(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileTableIncrementalTaskResultStore(dir)
	if err != nil { t.Fatal(err) }
	recordDir := filepath.Join(dir, "task-results")
	if err := os.MkdirAll(recordDir, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(recordDir, "broken.json"), []byte("{"), 0600); err != nil { t.Fatal(err) }
	if _, err := store.ListByRun("run-1"); err == nil { t.Fatal("expected corrupt record to fail closed") }
}
