package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoverStaleJoinOrderAccuracyLockRejectsOwnerSymlink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	lockPath := path + ".lock"
	ownerPath := filepath.Join(lockPath, "owner")
	expectedOwner := "known-owner-token"
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "external-owner")
	if err := os.WriteFile(external, []byte(expectedOwner), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, ownerPath); err != nil {
		t.Skipf("symlinks unavailable on this platform: %v", err)
	}

	err := RecoverStaleJoinOrderAccuracyLock(path, expectedOwner, true)
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("recovery must reject owner symlink, got %v", err)
	}
	info, err := os.Lstat(ownerPath)
	if err != nil {
		t.Fatalf("rejected recovery must preserve owner symlink: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("owner path was unexpectedly replaced: mode=%v", info.Mode())
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("rejected recovery must preserve lock directory: %v", err)
	}
	if got, err := os.ReadFile(external); err != nil || string(got) != expectedOwner {
		t.Fatalf("external owner target changed: value=%q err=%v", got, err)
	}
}

func TestLifecycleLockReleaseRejectsOwnerSymlink(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatal(err)
	}
	ownerPath := store.Path + ".lock/owner"
	owner, err := os.ReadFile(ownerPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ownerPath); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "external-owner")
	if err := os.WriteFile(external, owner, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, ownerPath); err != nil {
		t.Skipf("symlinks unavailable on this platform: %v", err)
	}

	if err := release(); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("release must reject owner symlink, got %v", err)
	}
	if _, err := os.Lstat(ownerPath); err != nil {
		t.Fatalf("failed release must preserve substituted owner path: %v", err)
	}
	if _, err := os.Stat(store.Path + ".lock"); err != nil {
		t.Fatalf("failed release must preserve lock directory: %v", err)
	}
}
