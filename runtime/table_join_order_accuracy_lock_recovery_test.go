package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoverStaleJoinAccuracyLockRequiresExplicitConfirmation(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatal(err)
	}
	owner, err := os.ReadFile(store.Path + ".lock/owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := RecoverStaleJoinOrderAccuracyLock(store.Path, string(owner), false); err == nil {
		t.Fatal("recovery without explicit no-active-writer confirmation must fail")
	}
	if _, err := os.Stat(store.Path + ".lock/owner"); err != nil {
		t.Fatalf("refused recovery must preserve lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverStaleJoinAccuracyLockRequiresMatchingOwner(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json")}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatal(err)
	}
	if err := RecoverStaleJoinOrderAccuracyLock(store.Path, "not-the-owner", true); err == nil {
		t.Fatal("recovery with mismatched owner token must fail")
	}
	if _, err := os.Stat(store.Path + ".lock/owner"); err != nil {
		t.Fatalf("mismatched recovery must preserve lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverStaleJoinAccuracyLockQuarantinesAndRemovesConfirmedOwner(t *testing.T) {
	store := &FileJoinOrderAccuracyStore{Path: filepath.Join(t.TempDir(), "accuracy.json"), LockTimeout: 50 * time.Millisecond}
	if _, err := store.AcquireLifecycleLock(); err != nil {
		t.Fatal(err)
	}
	owner, err := os.ReadFile(store.Path + ".lock/owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := RecoverStaleJoinOrderAccuracyLock(store.Path, string(owner), true); err != nil {
		t.Fatalf("confirmed recovery failed: %v", err)
	}
	if _, err := os.Stat(store.Path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canonical lock should be removed, stat error=%v", err)
	}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatalf("new owner should acquire after recovery: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}
