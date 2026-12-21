package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverUninitializedJoinAccuracyLockRequiresConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.Mkdir(path+".lock", 0700); err != nil {
		t.Fatal(err)
	}
	if err := RecoverUninitializedStaleJoinOrderAccuracyLock(path, false); err == nil {
		t.Fatal("recovery without explicit confirmation must fail")
	}
	if entries, err := os.ReadDir(path + ".lock"); err != nil || len(entries) != 0 {
		t.Fatalf("refused recovery must preserve the empty lock directory: entries=%v err=%v", entries, err)
	}
}

func TestRecoverUninitializedJoinAccuracyLockRejectsNonEmptyDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	lockPath := path + ".lock"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lockPath, "unexpected"), []byte("owner evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RecoverUninitializedStaleJoinOrderAccuracyLock(path, true); err == nil {
		t.Fatal("recovery must reject a lock directory containing any entry")
	}
	if data, err := os.ReadFile(filepath.Join(lockPath, "unexpected")); err != nil || string(data) != "owner evidence" {
		t.Fatalf("rejected recovery must preserve lock evidence: data=%q err=%v", data, err)
	}
}

func TestRecoverUninitializedJoinAccuracyLockAllowsReacquisition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.Mkdir(path+".lock", 0700); err != nil {
		t.Fatal(err)
	}
	if err := RecoverUninitializedStaleJoinOrderAccuracyLock(path, true); err != nil {
		t.Fatalf("recover empty stale lock: %v", err)
	}
	store := &FileJoinOrderAccuracyStore{Path: path}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatalf("acquire after recovery: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverUninitializedJoinAccuracyIOLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.Mkdir(path+".io.lock", 0700); err != nil {
		t.Fatal(err)
	}
	if err := RecoverUninitializedStaleJoinOrderAccuracyIOLock(path, true); err != nil {
		t.Fatalf("recover empty stale I/O lock: %v", err)
	}
}
