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

func TestWALCoordinationLockV1ConcurrentExclusiveAcquisition(t *testing.T) {
	const contenders = 32
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	start := make(chan struct{})
	type outcome struct {
		lock *fileResourceRecoveryTaskConsumerWALLockV1
		err error
	}
	results := make(chan outcome, contenders)
	for i := 0; i < contenders; i++ {
		go func() {
			<-start
			lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
			results <- outcome{lock: lock, err: err}
		}()
	}
	close(start)
	var winner *fileResourceRecoveryTaskConsumerWALLockV1
	failures := 0
	for i := 0; i < contenders; i++ {
		got := <-results
		if got.err == nil {
			if winner != nil {
				t.Fatal("more than one contender acquired the same WAL lock")
			}
			winner = got.lock
			continue
		}
		if !errors.Is(got.err, os.ErrExist) {
			t.Fatalf("unexpected acquisition error: %v", got.err)
		}
		failures++
	}
	if winner == nil || failures != contenders-1 {
		t.Fatalf("winner=%v exclusive failures=%d, want one winner and %d failures", winner != nil, failures, contenders-1)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("losing contenders removed or damaged winner lock: %v", err)
	}
	if err := winner.release(); err != nil {
		t.Fatalf("release winning lock: %v", err)
	}
	next, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil {
		t.Fatalf("lock unavailable after winner release: %v", err)
	}
	if err := next.release(); err != nil {
		t.Fatalf("release reacquired lock: %v", err)
	}
}

func TestWALCoordinationLockV1RejectsEmptyAndDirectoryPaths(t *testing.T) {
	if _, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(""); err == nil {
		t.Fatal("empty lock path was accepted")
	}
	directory := t.TempDir()
	if _, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(directory); err == nil {
		t.Fatal("directory path was accepted as a lock file")
	}
}

func TestWALCoordinationLockV1InjectedCreateFailure(t *testing.T) {
	wantErr := errors.New("injected create failure")
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.openFile = func(string, int, os.FileMode) (*os.File, error) {
		return nil, wantErr
	}
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	if _, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops); !errors.Is(err, wantErr) {
		t.Fatalf("create failure not propagated: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed create unexpectedly left a lock path: %v", err)
	}
}

func TestWALCoordinationLockV1InjectedDirectorySyncFailureCleansOwnedLock(t *testing.T) {
	wantErr := errors.New("injected directory sync failure")
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	calls := 0
	ops.syncDirectory = func(path string) error {
		calls++
		if calls == 1 {
			return wantErr
		}
		return syncResourceRecoveryTaskConsumerWALDirectoryV1(path)
	}
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	if _, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops); !errors.Is(err, wantErr) {
		t.Fatalf("directory sync failure not propagated: %v", err)
	}
	if calls < 2 {
		t.Fatalf("expected cleanup directory sync after failed acquisition, got %d calls", calls)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owned lock was not cleaned up after failed acquisition: %v", err)
	}
}

func TestWALCoordinationLockV1InjectedReleaseRemoveFailurePreservesPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("injected remove failure")
	lock.ops.remove = func(string) error { return wantErr }
	if err := lock.release(); !errors.Is(err, wantErr) {
		t.Fatalf("remove failure not propagated: %v", err)
	}
	if lock.file != nil {
		t.Fatal("lock descriptor was not closed after remove failure")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("lock path should remain for operator/recovery after failed remove: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("test cleanup: %v", err)
	}
}

func TestWALCoordinationLockV1InjectedReleaseDirectorySyncFailureReportsDurabilityError(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("injected release directory sync failure")
	lock.ops.syncDirectory = func(string) error { return wantErr }
	if err := lock.release(); !errors.Is(err, wantErr) {
		t.Fatalf("release directory sync failure not propagated: %v", err)
	}
	if lock.file != nil {
		t.Fatal("lock descriptor was not closed after directory sync failure")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock path should have been removed before directory sync failed: %v", err)
	}
}
