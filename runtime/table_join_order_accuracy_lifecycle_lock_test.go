package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPersistentJoinAccuracyFileStoreSerializesTrackerLifecycles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "accuracy.json")
	firstStore := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 40 * time.Millisecond}
	first, err := OpenPersistentJoinOrderAccuracyTracker(firstStore, 4, 10)
	if err != nil {
		t.Fatal(err)
	}

	secondStore := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 25 * time.Millisecond}
	if _, err := OpenPersistentJoinOrderAccuracyTracker(secondStore, 4, 1); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("second lifecycle should wait and time out while first owns lock, got %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := OpenPersistentJoinOrderAccuracyTracker(secondStore, 4, 1)
	if err != nil {
		t.Fatalf("second lifecycle should open after first closes: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("lifecycle lock directory should be removed after Close, stat error=%v", err)
	}
}

func TestPersistentJoinAccuracyReleasesLockWhenRestoreFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	store := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 50 * time.Millisecond}
	if _, err := OpenPersistentJoinOrderAccuracyTracker(store, 4, 1); err == nil {
		t.Fatal("corrupt snapshot must fail startup")
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatalf("startup failure leaked lifecycle lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func TestFileJoinOrderAccuracyLifecycleLockReleaseIsIdempotent(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{
		Path: filepath.Join(t.TempDir(), "accuracy.json"),
		LockTimeout: 50 * time.Millisecond,
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatalf("repeated release should be harmless: %v", err)
	}
}

func TestFileJoinOrderAccuracyLifecycleLockReleaseCanRetry(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{
		Path: filepath.Join(t.TempDir(), "accuracy.json"),
		LockTimeout: 50 * time.Millisecond,
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatal(err)
	}
	lockPath := store.Path + ".lock"
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	if err := release(); err == nil {
		t.Fatal("release should report an externally removed lock directory")
	}
	if err := os.Mkdir(lockPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatalf("release should be retryable after a transient error: %v", err)
	}
	if err := release(); err != nil {
		t.Fatalf("successful release should remain idempotent: %v", err)
	}
}
