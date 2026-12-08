package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const (
	joinAccuracyLockHelperEnv = "GO_M_JOIN_ACCURACY_LOCK_HELPER"
	joinAccuracyLockPathEnv = "GO_M_JOIN_ACCURACY_LOCK_PATH"
	joinAccuracyLockReadyEnv = "GO_M_JOIN_ACCURACY_LOCK_READY"
	joinAccuracyLockReleaseEnv = "GO_M_JOIN_ACCURACY_LOCK_RELEASE"
)

func TestJoinAccuracyLifecycleLockSubprocessHelper(t *testing.T) {
	mode := os.Getenv(joinAccuracyLockHelperEnv)
	if mode == "" {
		return
	}
	store := &FileJoinOrderAccuracyStore{
		Path: os.Getenv(joinAccuracyLockPathEnv),
		LockTimeout: 500 * time.Millisecond,
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatalf("helper acquire lock: %v", err)
	}
	if err := os.WriteFile(os.Getenv(joinAccuracyLockReadyEnv), []byte("ready"), 0600); err != nil {
		t.Fatalf("helper signal readiness: %v", err)
	}
	if mode == "crash" {
		// Deliberately bypass release to model abrupt process termination.
		os.Exit(0)
	}
	if mode != "hold" {
		t.Fatalf("unknown helper mode %q", mode)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(os.Getenv(joinAccuracyLockReleaseEnv)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper timed out waiting for parent release signal")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := release(); err != nil {
		t.Fatalf("helper release lock: %v", err)
	}
}

func startJoinAccuracyLockHelper(t *testing.T, mode, snapshotPath string) (*exec.Cmd, string, string) {
	t.Helper()
	dir := t.TempDir()
	readyPath := filepath.Join(dir, "ready")
	releasePath := filepath.Join(dir, "release")
	cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAccuracyLifecycleLockSubprocessHelper$")
	cmd.Env = append(os.Environ(),
		joinAccuracyLockHelperEnv+"="+mode,
		joinAccuracyLockPathEnv+"="+snapshotPath,
		joinAccuracyLockReadyEnv+"="+readyPath,
		joinAccuracyLockReleaseEnv+"="+releasePath,
	)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start lock helper: %v", err)
	}
	waitForFile(t, readyPath, 5*time.Second)
	return cmd, readyPath, releasePath
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for file %q", path)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestFileJoinOrderAccuracyLifecycleLockSerializesAcrossProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	cmd, _, releasePath := startJoinAccuracyLockHelper(t, "hold", path)
	store := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 40 * time.Millisecond}
	if _, err := store.AcquireLifecycleLock(); err == nil {
		t.Fatal("parent acquired lifecycle lock while child owns it")
	}
	if err := os.WriteFile(releasePath, []byte("release"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("lock helper failed: %v", err)
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatalf("parent should acquire after child release: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func TestFileJoinOrderAccuracyLifecycleLockCrashLeavesRecoverableEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	cmd, _, _ := startJoinAccuracyLockHelper(t, "crash", path)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("crash helper failed: %v", err)
	}
	lockPath := path + ".lock"
	if _, err := os.Stat(filepath.Join(lockPath, "owner")); err != nil {
		t.Fatalf("crashed owner evidence should remain for operator recovery: %v", err)
	}
	store := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 30 * time.Millisecond}
	if _, err := store.AcquireLifecycleLock(); err == nil {
		t.Fatal("stale lock must not be silently stolen after process exit")
	}
	// The child has exited and the test now performs the same explicit,
	// owner-token-guarded recovery available to operators.
	owner, err := os.ReadFile(filepath.Join(lockPath, "owner"))
	if err != nil {
		t.Fatal(err)
	}
	if err := RecoverStaleJoinOrderAccuracyLock(path, string(owner), true); err != nil {
		t.Fatalf("explicit stale-lock recovery failed: %v", err)
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatalf("explicitly recovered lock should be acquirable: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}


func TestFileJoinOrderAccuracyStaleIOLockRequiresExplicitRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	cmd, _, _ := startJoinAccuracyLockHelper(t, "crash", path+".io")
	if err := cmd.Wait(); err != nil {
		t.Fatalf("I/O lock crash helper failed: %v", err)
	}
	owner, err := os.ReadFile(filepath.Join(path+".io.lock", "owner"))
	if err != nil {
		t.Fatal(err)
	}
	store := &FileJoinOrderAccuracyStore{Path: path, LockTimeout: 30 * time.Millisecond}
	if err := store.Save(JoinOrderAccuracySnapshot{}); err == nil {
		t.Fatal("Save must not silently steal an abandoned I/O lock")
	}
	if err := RecoverStaleJoinOrderAccuracyIOLock(path, string(owner), false); err == nil {
		t.Fatal("stale I/O lock recovery requires explicit no-active-writer confirmation")
	}
	if err := RecoverStaleJoinOrderAccuracyIOLock(path, "wrong-owner", true); err == nil {
		t.Fatal("stale I/O lock recovery must verify the inspected owner token")
	}
	if err := RecoverStaleJoinOrderAccuracyIOLock(path, string(owner), true); err != nil {
		t.Fatalf("explicit stale I/O lock recovery failed: %v", err)
	}
	tracker, err := NewJoinOrderAccuracyTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatalf("Save after explicit I/O lock recovery: %v", err)
	}
	if _, err := store.Load(); err != nil {
		t.Fatalf("Load after explicit I/O lock recovery: %v", err)
	}
}
