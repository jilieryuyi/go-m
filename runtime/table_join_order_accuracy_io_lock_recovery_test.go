package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverStaleJoinOrderAccuracyIOLockRequiresExplicitConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	lockPath := path + ".io.lock"
	owner := "io-owner-token"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lockPath, "owner"), []byte(owner), 0600); err != nil {
		t.Fatal(err)
	}

	if err := RecoverStaleJoinOrderAccuracyIOLock(path, owner, false); err == nil {
		t.Fatal("I/O lock recovery without explicit confirmation must fail")
	}
	if _, err := os.Stat(filepath.Join(lockPath, "owner")); err != nil {
		t.Fatalf("refused I/O lock recovery must preserve owner file: %v", err)
	}
	if err := RecoverStaleJoinOrderAccuracyIOLock(path, owner, true); err != nil {
		t.Fatalf("I/O lock recovery with matching owner and confirmation failed: %v", err)
	}
	if _, err := os.Stat(lockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recovered I/O lock directory still exists: %v", err)
	}
}
