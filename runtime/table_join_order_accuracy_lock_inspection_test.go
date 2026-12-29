package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectJoinOrderAccuracyLocksMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	report, err := InspectJoinOrderAccuracyLocks(path)
	if err != nil {
		t.Fatal(err)
	}
	if report.SnapshotPath != path || report.Lifecycle.Exists || report.IO.Exists {
		t.Fatalf("unexpected missing-lock report: %+v", report)
	}
}

func TestInspectJoinOrderAccuracyLocksReportsEmptyAndOwnerToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.Mkdir(path+".lock", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".io.lock", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path+".io.lock", "owner"), []byte("owner-token"), 0600); err != nil {
		t.Fatal(err)
	}

	report, err := InspectJoinOrderAccuracyLocks(path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Lifecycle.Exists || !report.Lifecycle.Empty || report.Lifecycle.OwnerToken != "" {
		t.Fatalf("unexpected lifecycle inspection: %+v", report.Lifecycle)
	}
	if !report.IO.Exists || report.IO.Empty || report.IO.OwnerToken != "owner-token" {
		t.Fatalf("unexpected I/O inspection: %+v", report.IO)
	}
}

func TestInspectJoinOrderAccuracyLocksRejectsEmptyPath(t *testing.T) {
	if _, err := InspectJoinOrderAccuracyLocks(""); err == nil {
		t.Fatal("empty snapshot path must fail")
	}
}

func TestInspectJoinOrderAccuracyLocksDoesNotFollowOwnerSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "accuracy.json")
	if err := os.Mkdir(path+".lock", 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "outside-owner")
	if err := os.WriteFile(target, []byte("do-not-read"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(path+".lock", "owner")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	report, err := InspectJoinOrderAccuracyLocks(path)
	if err != nil {
		t.Fatal(err)
	}
	if report.Lifecycle.OwnerToken != "" {
		t.Fatalf("inspection must not follow owner symlink: %+v", report.Lifecycle)
	}
}
