package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateJoinAccuracyLockOwnerDoesNotFollowExistingSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "outside")
	if err := os.WriteFile(target, []byte("preserve-me"), 0600); err != nil {
		t.Fatal(err)
	}
	owner := filepath.Join(dir, "owner")
	if err := os.Symlink(target, owner); err != nil {
		t.Skipf("symlinks unavailable on this platform: %v", err)
	}

	if err := createJoinAccuracyLockOwner(owner, "new-token"); err == nil {
		t.Fatal("exclusive owner creation must reject an existing symlink")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "preserve-me" {
		t.Fatalf("symlink target must remain unchanged: value=%q err=%v", got, err)
	}
	info, err := os.Lstat(owner)
	if err != nil {
		t.Fatalf("existing owner symlink must remain present: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("existing owner path was unexpectedly replaced: mode=%v", info.Mode())
	}
}

func TestCreateJoinAccuracyLockOwnerCreatesPrivateRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner")
	if err := createJoinAccuracyLockOwner(path, "owner-token"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("owner marker must be a regular file, got %v", info.Mode())
	}
	if hostEnforcesPosixFileModes() && info.Mode().Perm()&0077 != 0 {
		t.Fatalf("owner marker permissions must not be group/world accessible, got %v", info.Mode().Perm())
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "owner-token" {
		t.Fatalf("owner marker content mismatch: value=%q err=%v", got, err)
	}
	if err := createJoinAccuracyLockOwner(path, "replacement"); err == nil {
		t.Fatal("exclusive owner creation must reject an existing regular file")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "owner-token" {
		t.Fatalf("failed exclusive create must preserve existing owner: value=%q err=%v", got, err)
	}
}
