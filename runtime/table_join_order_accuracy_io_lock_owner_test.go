package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverStaleJoinOrderAccuracyIOLockRejectsOwnerMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	lockPath := path + ".io.lock"
	owner := "persisted-io-owner"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lockPath, "owner"), []byte(owner), 0600); err != nil {
		t.Fatal(err)
	}

	if err := RecoverStaleJoinOrderAccuracyIOLock(path, "different-owner", true); err == nil {
		t.Fatal("I/O lock recovery with mismatched owner must fail")
	}
	got, err := os.ReadFile(filepath.Join(lockPath, "owner"))
	if err != nil {
		t.Fatalf("mismatched recovery must preserve owner file: %v", err)
	}
	if string(got) != owner {
		t.Fatalf("owner changed after rejected recovery: got %q, want %q", got, owner)
	}
}
