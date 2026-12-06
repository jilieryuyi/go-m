package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWALCoordinationLockV1ExclusiveAndDurableLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil { t.Fatal(err) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0600 { t.Fatalf("lock permissions = %o, want 600", info.Mode().Perm()) }
	if _, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path); !errors.Is(err, os.ErrExist) {
		t.Fatalf("second acquisition did not fail exclusively: %v", err)
	}
	if err := lock.release(); err != nil { t.Fatal(err) }
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("released lock path still exists: %v", err)
	}
	again, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil { t.Fatalf("lock could not be reacquired after release: %v", err) }
	if err := again.release(); err != nil { t.Fatal(err) }
}

func TestWALCoordinationLockV1ReleaseDoesNotRemoveReplacedPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(path); err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, []byte("replacement-owner"), 0600); err != nil { t.Fatal(err) }
	if err := lock.release(); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
		t.Fatalf("release did not report lost lock ownership: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil { t.Fatalf("replacement lock was removed: %v", err) }
	if string(data) != "replacement-owner" { t.Fatalf("replacement lock changed: %q", data) }
}
