package runtime

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

type walLockCloseErrorFileV1 struct {
	*os.File
	closeErr error
}

func (f walLockCloseErrorFileV1) Close() error {
	_ = f.File.Close()
	return f.closeErr
}

func TestWALCoordinationLockV1ExclusiveAndDurableLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil { t.Fatal(err) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if hostEnforcesPosixFileModes() && info.Mode().Perm() != 0600 { t.Fatalf("lock permissions = %o, want 600", info.Mode().Perm()) }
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
	// Simulate the lock path having been replaced by a different inode. On
	// Windows the open descriptor pins the original path so it cannot be
	// unlinked, so inject the replacement through the lstat seam instead.
	replacement := filepath.Join(t.TempDir(), "replacement.lock")
	if err := os.WriteFile(replacement, []byte("replacement-owner"), 0600); err != nil { t.Fatal(err) }
	replacementInfo, err := os.Stat(replacement)
	if err != nil { t.Fatal(err) }
	lock.ops.lstat = func(string) (os.FileInfo, error) { return replacementInfo, nil }
	removed := 0
	lock.ops.remove = func(string) error { removed++; return nil }
	if err := lock.release(); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
		t.Fatalf("release did not report lost lock ownership: %v", err)
	}
	if removed != 0 {
		t.Fatalf("release removed a replaced path %d times", removed)
	}
	data, err := os.ReadFile(replacement)
	if err != nil { t.Fatalf("replacement lock was removed: %v", err) }
	if string(data) != "replacement-owner" { t.Fatalf("replacement lock changed: %q", data) }
}

func TestWALCoordinationLockV1ConcurrentExclusiveAcquisition(t *testing.T) {
	const contenders = 32
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	// This test covers exclusive pathname ownership, not durability. Keep
	// directory flushing out of the contention critical path; injected sync
	// tests below cover persistence failures separately.
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.syncDirectory = func(string) error { return nil }
	start := make(chan struct{})
	type outcome struct {
		lock *fileResourceRecoveryTaskConsumerWALLockV1
		err error
	}
	results := make(chan outcome, contenders)
	for i := 0; i < contenders; i++ {
		go func() {
			<-start
			lock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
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
	next, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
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
	ops.openFile = func(string, int, os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) {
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


type injectedWALLockFileV1 struct {
	file *os.File
	chmodErr error
	writeErr error
	syncErr error
	statErr error
	statErrOnce bool
	closeErr error
}

func (f *injectedWALLockFileV1) Write(p []byte) (int, error) {
	if f.writeErr != nil { return 0, f.writeErr }
	return f.file.Write(p)
}
func (f *injectedWALLockFileV1) Chmod(mode os.FileMode) error {
	if f.chmodErr != nil { return f.chmodErr }
	return f.file.Chmod(mode)
}
func (f *injectedWALLockFileV1) Sync() error {
	if f.syncErr != nil { return f.syncErr }
	return f.file.Sync()
}
func (f *injectedWALLockFileV1) Stat() (os.FileInfo, error) {
	if f.statErr != nil {
		err := f.statErr
		f.statErr = nil
		return nil, err
	}
	return f.file.Stat()
}
func (f *injectedWALLockFileV1) Close() error {
	err := f.file.Close()
	return errors.Join(err, f.closeErr)
}

func TestWALCoordinationLockV1InjectedFileOperationFailuresCleanOwnedPath(t *testing.T) {
	var wantCloseErr error
	tests := []struct {
		name string
		configure func(*injectedWALLockFileV1, error)
	}{
		{name:"chmod", configure:func(f *injectedWALLockFileV1, err error) { f.chmodErr = err }},
		{name:"write", configure:func(f *injectedWALLockFileV1, err error) { f.writeErr = err }},
		{name:"file sync", configure:func(f *injectedWALLockFileV1, err error) { f.syncErr = err }},
		{name:"stat", configure:func(f *injectedWALLockFileV1, err error) { f.statErr = err; f.statErrOnce = true }},
		{name:"close during cleanup", configure:func(f *injectedWALLockFileV1, err error) { f.chmodErr = fmt.Errorf("trigger cleanup: %w", err); wantCloseErr = errors.New("injected close failure"); f.closeErr = wantCloseErr }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantErr := errors.New("injected " + tt.name + " failure")
			wantCloseErr = nil
			ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
			var wrapped *injectedWALLockFileV1
			ops.openFile = func(path string, flag int, mode os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) {
				file, err := os.OpenFile(path, flag, mode)
				if err != nil { return nil, err }
				wrapped = &injectedWALLockFileV1{file:file}
				tt.configure(wrapped, wantErr)
				return wrapped, nil
			}
			path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
			_, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
			if !errors.Is(err, wantErr) {
				t.Fatalf("injected file operation error not propagated: %v", err)
			}
			if wantCloseErr != nil && !errors.Is(err, wantCloseErr) {
				t.Fatalf("cleanup close error not propagated: %v", err)
			}
			if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("failed acquisition left owned lock path behind: %v", statErr)
			}
		})
	}
}

func TestWALCoordinationLockV1InjectedReleaseCloseFailureIsReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil { t.Fatal(err) }
	wantErr := errors.New("injected release close failure")
	lock.file = &injectedWALLockFileV1{file:lock.file.(*os.File), closeErr:wantErr}
	if err := lock.release(); !errors.Is(err, wantErr) {
		t.Fatalf("release close error not propagated: %v", err)
	}
	if lock.file != nil { t.Fatal("file handle retained after close failure") }
	// The descriptor is closed before unlink so Windows can remove the path.
	// A close failure skips removal, leaving the path for operator recovery.
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("lock path should remain after release close failure: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("test cleanup: %v", err)
	}
}

func TestWALCoordinationLockV1VerifyDetectsMissingAndReplacedPath(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), ".wal.lock")
		lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
		if err != nil { t.Fatal(err) }
		// Inject the vanished path: Windows pins the open descriptor so the
		// file cannot be unlinked while the lock owns it.
		lock.ops.lstat = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
		if err := lock.verify(); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
			t.Fatalf("verify missing path error=%v, want lock-lost", err)
		}
		if err := lock.release(); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
			t.Fatalf("release missing path error=%v, want lock-lost", err)
		}
	})

	t.Run("replaced", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), ".wal.lock")
		lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
		if err != nil { t.Fatal(err) }
		replacement := filepath.Join(t.TempDir(), "replacement.lock")
		if err := os.WriteFile(replacement, []byte("replacement"), 0600); err != nil { t.Fatal(err) }
		replacementInfo, err := os.Stat(replacement)
		if err != nil { t.Fatal(err) }
		lock.ops.lstat = func(string) (os.FileInfo, error) { return replacementInfo, nil }
		if err := lock.verify(); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
			t.Fatalf("verify replaced path error=%v, want lock-lost", err)
		}
		if err := lock.release(); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
			t.Fatalf("release replaced path error=%v, want lock-lost", err)
		}
		data, err := os.ReadFile(replacement)
		if err != nil { t.Fatal(err) }
		if string(data) != "replacement" { t.Fatalf("replacement path changed: %q", data) }
	})
}

func TestWALCoordinationLockV1VerifyPreservesFilesystemErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil { t.Fatal(err) }
	injected := errors.New("injected lstat permission failure")
	lock.ops.lstat = func(string) (os.FileInfo, error) { return nil, injected }
	if err := lock.verify(); !errors.Is(err, injected) {
		t.Fatalf("verify did not preserve filesystem error: %v", err)
	}
	if err := lock.release(); !errors.Is(err, injected) {
		t.Fatalf("release did not preserve filesystem error: %v", err)
	}
}

func TestWALCoordinationLockV1RequiresLifecycleGateForRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil { t.Fatal(err) }
	wantErr := errors.New("injected lifecycle gate failure")
	lock.ops.acquireGate = func(string) (func() error, error) { return nil, wantErr }
	if err := lock.release(); !errors.Is(err, wantErr) {
		t.Fatalf("release did not preserve gate failure: %v", err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("lock path was removed without holding lifecycle gate: %v", err)
	}
	if err := os.Remove(path); err != nil { t.Fatal(err) }
}

func TestWALCoordinationLockV1ReleaseJoinsDirectorySyncAndGateReleaseFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil {
		t.Fatal(err)
	}
	syncErr := errors.New("injected lock removal directory sync failure")
	gateErr := errors.New("injected lifecycle gate release failure")
	gateReleaseCalls := 0
	lock.ops.syncDirectory = func(string) error { return syncErr }
	lock.ops.acquireGate = func(string) (func() error, error) {
		return func() error {
			gateReleaseCalls++
			return gateErr
		}, nil
	}

	err = lock.release()
	if !errors.Is(err, syncErr) || !errors.Is(err, gateErr) {
		t.Fatalf("release error = %v, want directory sync and gate release failures", err)
	}
	if gateReleaseCalls != 1 {
		t.Fatalf("gate release calls = %d, want 1 even after directory sync failure", gateReleaseCalls)
	}
	if lock.file != nil {
		t.Fatal("lock descriptor retained after release")
	}
	if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("lock path should be unlinked despite durability uncertainty: %v", statErr)
	}
}

func TestWALCoordinationLockV1AcquireDoesNotRemoveReplacedPathDuringCleanup(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	replacement := filepath.Join(t.TempDir(), "replacement.lock")
	if err := os.WriteFile(replacement, []byte("replacement-owner"), 0600); err != nil {
		t.Fatal(err)
	}
	replacementInfo, err := os.Stat(replacement)
	if err != nil {
		t.Fatal(err)
	}
	createErr := errors.New("injected chmod failure before cleanup")
	var removeCalls int
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.openFile = func(path string, flag int, mode os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) {
		file, err := os.OpenFile(path, flag, mode)
		if err != nil {
			return nil, err
		}
		return &injectedWALLockFileV1{file: file, chmodErr: createErr}, nil
	}
	var lstatCalls int
	ops.lstat = func(string) (os.FileInfo, error) {
		lstatCalls++
		if lstatCalls == 1 {
			// Acquisition preflight observes absence; cleanup revalidation
			// observes the replacement installed after the injected failure.
			return nil, os.ErrNotExist
		}
		return replacementInfo, nil
	}
	ops.remove = func(string) error {
		removeCalls++
		return nil
	}

	_, err = acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
	if !errors.Is(err, createErr) || !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
		t.Fatalf("acquire error = %v, want chmod and lost-ownership errors", err)
	}
	if removeCalls != 0 {
		t.Fatalf("cleanup removed a path after ownership changed: remove calls = %d", removeCalls)
	}
	if _, statErr := os.Lstat(path); statErr != nil {
		t.Fatalf("cleanup unexpectedly removed the original lock path: %v", statErr)
	}
	data, readErr := os.ReadFile(replacement)
	if readErr != nil || string(data) != "replacement-owner" {
		t.Fatalf("replacement path was changed: data=%q err=%v", data, readErr)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("test cleanup lock path: %v", err)
	}
}

func TestWALCoordinationLockV1AcquirePreservesCloseAndCleanupFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	closeErr := errors.New("injected lock descriptor close failure")
	gateErr := errors.New("injected lifecycle gate release failure")
	removeErr := errors.New("injected owned lock removal failure")
	var opened *os.File
	var removeCalls, directorySyncs int
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.openFile = func(path string, flag int, mode os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) {
		file, err := os.OpenFile(path, flag, mode)
		if err != nil {
			return nil, err
		}
		opened = file
		return walLockCloseErrorFileV1{File: file, closeErr: closeErr}, nil
	}
	ops.acquireGate = func(string) (func() error, error) {
		return func() error { return gateErr }, nil
	}
	ops.remove = func(string) error {
		removeCalls++
		return removeErr
	}
	ops.syncDirectory = func(string) error {
		directorySyncs++
		return nil
	}

	_, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
	if !errors.Is(err, gateErr) || !errors.Is(err, closeErr) || !errors.Is(err, removeErr) {
		t.Fatalf("acquire error = %v, want gate, close, and cleanup failures", err)
	}
	if opened == nil {
		t.Fatal("lock file was not opened")
	}
	if _, statErr := opened.Stat(); statErr == nil {
		t.Fatal("underlying lock descriptor remained open")
	}
	if removeCalls != 1 {
		t.Fatalf("owned lock removal attempts = %d, want 1 despite close error", removeCalls)
	}
	if directorySyncs != 1 {
		t.Fatalf("directory sync calls = %d, want initial durable publication only", directorySyncs)
	}
	if _, statErr := os.Lstat(path); statErr != nil {
		t.Fatalf("injected removal failure should leave path for recovery: %v", statErr)
	}
}

func TestWALCoordinationLockV1AcquireCleansOwnedPathWhenLifecycleGateReleaseFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	wantErr := errors.New("injected create lifecycle gate release failure")
	var gateCalls, gateReleaseCalls, directorySyncs int
	var opened *os.File
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.openFile = func(path string, flag int, mode os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) {
		file, err := os.OpenFile(path, flag, mode)
		if err == nil {
			opened = file
		}
		return file, err
	}
	ops.acquireGate = func(string) (func() error, error) {
		gateCalls++
		return func() error {
			gateReleaseCalls++
			return wantErr
		}, nil
	}
	ops.syncDirectory = func(string) error {
		directorySyncs++
		return nil
	}

	if _, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops); !errors.Is(err, wantErr) {
		t.Fatalf("acquire error = %v, want lifecycle gate release failure", err)
	}
	if opened == nil {
		t.Fatal("lock file was not opened")
	}
	if _, err := opened.Stat(); err == nil {
		t.Fatal("lock descriptor remained open after failed acquisition")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed acquisition left its owned lock path behind: %v", err)
	}
	if gateCalls != 1 {
		t.Fatalf("lifecycle gate acquisitions = %d, want 1", gateCalls)
	}
	if gateReleaseCalls != 1 {
		t.Fatalf("lifecycle gate releases = %d, want 1", gateReleaseCalls)
	}
	if directorySyncs != 2 {
		t.Fatalf("directory sync calls = %d, want initial publication and cleanup", directorySyncs)
	}
}

func TestWALCoordinationLockV1ReleaseReportsLifecycleGateReleaseFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("injected lifecycle gate release failure")
	lock.ops.acquireGate = func(string) (func() error, error) {
		return func() error { return wantErr }, nil
	}
	directorySyncs := 0
	lock.ops.syncDirectory = func(string) error {
		directorySyncs++
		return nil
	}

	if err := lock.release(); !errors.Is(err, wantErr) {
		t.Fatalf("release did not preserve lifecycle gate release error: %v", err)
	}
	if lock.file != nil {
		t.Fatal("lock descriptor remained open after release")
	}
	if directorySyncs != 1 {
		t.Fatalf("directory sync calls = %d, want 1", directorySyncs)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock path remains after successful unlink: %v", err)
	}
}

func TestWALCoordinationLockV1UsesLifecycleGateForCreateAndRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal.lock")
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	calls := 0
	ops.acquireGate = func(directory string) (func() error, error) {
		calls++
		return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(directory)
	}
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
	if err != nil { t.Fatal(err) }
	if calls != 1 { t.Fatalf("gate acquisitions after create=%d want=1", calls) }
	if err := lock.release(); err != nil { t.Fatal(err) }
	if calls != 2 { t.Fatalf("gate acquisitions after release=%d want=2", calls) }
}


func TestWALCoordinationLockV1ReleasePreservesReplacementInstalledDuringClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	replacement := []byte("replacement lock owned by another actor")
	ownedPath := path + ".owned"
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.openFile = func(path string, flag int, mode os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) {
		file, err := os.OpenFile(path, flag, mode)
		if err != nil { return nil, err }
		return walLockCloseErrorFileV1{File: file, closeErr: nil}, nil
	}
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
	if err != nil { t.Fatal(err) }

	// Replace the pathname from the descriptor-close boundary. The owned
	// inode is moved aside and a foreign lock file takes its former name.
	lock.file = walLockCloseReplacePathFileV1{
		fileResourceRecoveryTaskConsumerWALLockFileV1: lock.file,
		replace: func() error {
			if err := os.Rename(path, ownedPath); err != nil { return err }
			return os.WriteFile(path, replacement, 0600)
		},
	}
	err = lock.release()
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
		t.Fatalf("release error=%v, want lost-lock ownership refusal", err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil { t.Fatalf("replacement lock was removed: %v", readErr) }
	if !bytes.Equal(got, replacement) { t.Fatalf("replacement lock changed: %q", got) }
	if _, statErr := os.Stat(ownedPath); statErr != nil { t.Fatalf("original lock inode backup missing: %v", statErr) }
}

type walLockCloseReplacePathFileV1 struct {
	fileResourceRecoveryTaskConsumerWALLockFileV1
	replace func() error
}

func (f walLockCloseReplacePathFileV1) Close() error {
	closeErr := f.fileResourceRecoveryTaskConsumerWALLockFileV1.Close()
	if closeErr != nil { return closeErr }
	return f.replace()
}


func TestWALCoordinationLockV1ClassifiesConcurrentCreateRaceAsExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	wantOpenErr := errors.New("injected Windows sharing violation")
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.openFile = func(string, int, os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) {
		// Model another process winning O_EXCL after our initial Lstat.
		if err := os.WriteFile(path, []byte("winner"), 0600); err != nil {
			return nil, err
		}
		return nil, wantOpenErr
	}
	lock, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
	if lock != nil {
		t.Fatal("acquisition returned a lock after losing the create race")
	}
	if !errors.Is(err, os.ErrExist) || !errors.Is(err, wantOpenErr) {
		t.Fatalf("create race error = %v, want both os.ErrExist and underlying sharing error", err)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil || string(data) != "winner" {
		t.Fatalf("concurrent winner path was modified: data=%q err=%v", data, readErr)
	}
}

func TestWALCoordinationLockV1ExistingPathAvoidsPlatformOpenContention(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wal-rotation.lock")
	owner, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := owner.release(); err != nil {
			t.Errorf("release owning lock: %v", err)
		}
	}()

	ownerInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	wantOpenErr := errors.New("injected Windows sharing violation")
	openCalls := 0
	ops := defaultFileResourceRecoveryTaskConsumerWALLockOpsV1()
	ops.openFile = func(string, int, os.FileMode) (fileResourceRecoveryTaskConsumerWALLockFileV1, error) {
		openCalls++
		return nil, wantOpenErr
	}

	contender, err := acquireFileResourceRecoveryTaskConsumerWALLockWithOpsV1(path, ops)
	if contender != nil {
		t.Fatal("contender acquired an already-owned lock")
	}
	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing lock error = %v, want os.ErrExist contention", err)
	}
	if errors.Is(err, wantOpenErr) {
		t.Fatalf("existing-path preflight unexpectedly attempted platform open: %v", err)
	}
	if openCalls != 0 {
		t.Fatalf("openFile calls = %d, want 0 for an existing lock path", openCalls)
	}
	currentInfo, err := os.Stat(path)
	if err != nil {
		t.Fatalf("owner lock path disappeared after contention: %v", err)
	}
	if !os.SameFile(ownerInfo, currentInfo) {
		t.Fatal("contender changed the identity of the owning lock path")
	}
	if err := owner.verify(); err != nil {
		t.Fatalf("original owner lost its lock after contention: %v", err)
	}
}
