//go:build linux

package runtime

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func acquireWALCleanupTestGate(t *testing.T, dir string) {
	t.Helper()
	release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	})
}

func TestCleanupStaleWALJournalTempsV1RemovesOnlyOldPrivateSingleLinkFiles(t *testing.T) {
	dir := t.TempDir()
	acquireWALCleanupTestGate(t, dir)
	now := time.Now().UTC()
	old := now.Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	stale := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"stale"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(stale, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"fresh"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(fresh, []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	hardlinked := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"linked"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(hardlinked, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "temp-alias")
	if err := os.Link(hardlinked, alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(hardlinked, old, old); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"symlink"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.Symlink(stale, symlink); err != nil {
		t.Fatal(err)
	}
	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d want=1", removed)
	}
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale temp remains: %v", err)
	}
	for _, path := range []string{fresh, hardlinked, symlink, alias} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("protected path %q was removed: %v", path, err)
		}
	}
}

func TestCleanupStaleWALJournalTempsV1DoesNotRemoveUnrelatedFiles(t *testing.T) {
	dir := t.TempDir()
	acquireWALCleanupTestGate(t, dir)
	now := time.Now().UTC()
	unrelated := filepath.Join(dir, "application.tmp")
	if err := os.WriteFile(unrelated, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-48 * time.Hour)
	if err := os.Chtimes(unrelated, old, old); err != nil {
		t.Fatal(err)
	}
	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 0 {
		t.Fatalf("removed=%d want=0", removed)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated file removed: %v", err)
	}
}

func TestCleanupStaleWALJournalTempsV1RequiresReferenceTime(t *testing.T) {
	if _, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(t.TempDir(), time.Time{}); err == nil {
		t.Fatal("zero reference time was accepted")
	}
}

func TestCleanupStaleWALJournalTempsV1RemainsAnchoredAfterDirectoryPathReplacement(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "wal")
	moved := filepath.Join(root, "wal-original")
	outside := filepath.Join(root, "replacement")
	for _, path := range []string{dir, outside} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	name := resourceRecoveryTaskConsumerWALJournalTempPrefixV1 + "pinned" + resourceRecoveryTaskConsumerWALJournalTempSuffixV1
	stale := filepath.Join(dir, name)
	if err := os.WriteFile(stale, []byte("original stale temp"), 0600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(outside, name)
	if err := os.WriteFile(replacement, []byte("replacement must survive"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, old, old); err != nil {
		t.Fatal(err)
	}
	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithDirectorySyncV1(
		dir,
		now,
		func(pinned *os.File) error { return pinned.Sync() },
		func() error {
			if err := os.Rename(dir, moved); err != nil {
				return err
			}
			return os.Symlink(outside, dir)
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d want=1", removed)
	}
	if _, err := os.Lstat(filepath.Join(moved, name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original pinned directory temp was not removed: %v", err)
	}
	got, err := os.ReadFile(replacement)
	if err != nil {
		t.Fatalf("replacement directory entry was affected: %v", err)
	}
	if string(got) != "replacement must survive" {
		t.Fatalf("replacement file changed: %q", got)
	}
}

func TestCleanupStaleWALJournalTempsV1SkipsFIFOAndNonPrivateCandidates(t *testing.T) {
	dir := t.TempDir()
	acquireWALCleanupTestGate(t, dir)
	now := time.Now().UTC()
	old := now.Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	fifo := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"fifo"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(fifo, old, old); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"directory"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(directory, old, old); err != nil {
		t.Fatal(err)
	}
	wrongMode := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"wrong-mode"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(wrongMode, []byte("preserve"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(wrongMode, old, old); err != nil {
		t.Fatal(err)
	}
	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 0 {
		t.Fatalf("removed=%d want=0", removed)
	}
	for _, path := range []string{fifo, directory, wrongMode} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("candidate %q was removed: %v", path, err)
		}
	}
}

func TestCleanupStaleWALJournalTempsV1SkipsUnixSocketCandidates(t *testing.T) {
	// Unix-domain socket paths are limited to 108 bytes on Linux. t.TempDir
	// includes this long test name in its path, which can exceed that limit.
	dir, err := os.MkdirTemp("", "wal-sock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("remove temporary WAL socket directory: %v", err)
		}
	})
	acquireWALCleanupTestGate(t, dir)
	now := time.Now().UTC()
	old := now.Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	socketPath := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"socket"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stale := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"stale"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(stale, []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, now)
	if err != nil {
		t.Fatalf("cleanup must skip a socket candidate: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d want=1", removed)
	}
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale regular temp remains: %v", err)
	}
	if info, err := os.Lstat(socketPath); err != nil {
		t.Fatalf("socket candidate was removed: %v", err)
	} else if info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("socket candidate changed type: %v", info.Mode())
	}
}

func TestCleanupStaleWALJournalTempsV1ReportsDirectorySyncFailureAfterRemoval(t *testing.T) {
	dir := t.TempDir()
	acquireWALCleanupTestGate(t, dir)
	now := time.Now().UTC()
	stale := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"sync-failure"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(stale, []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	syncFailure := errors.New("injected pinned directory sync failure")
	syncCalls := 0
	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithDirectorySyncV1(
		dir,
		now,
		func(*os.File) error {
			syncCalls++
			return syncFailure
		},
		nil,
	)
	if !errors.Is(err, syncFailure) {
		t.Fatalf("cleanup error=%v, want pinned directory sync failure", err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d want=1 after unlink before sync failure", removed)
	}
	if syncCalls != 1 {
		t.Fatalf("directory sync calls=%d want=1", syncCalls)
	}
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale temp should remain unlinked despite sync failure: %v", err)
	}
}

func TestCleanupStaleWALJournalTempsV1SyncsPartialRemovalBeforeCandidateError(t *testing.T) {
	dir := t.TempDir()
	acquireWALCleanupTestGate(t, dir)
	now := time.Now().UTC()
	old := now.Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)

	stale := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"a-stale"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(stale, []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	unreadable := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"z-unreadable"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(unreadable, []byte("not readable"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(unreadable, old, old); err != nil {
		t.Fatal(err)
	}
	syncFailure := errors.New("injected partial-removal directory sync failure")
	syncCalls := 0
	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithOpenatV1(
		dir,
		now,
		func(*os.File) error {
			syncCalls++
			return syncFailure
		},
		nil,
		func(dirFD int, name string, flags int, mode uint32) (int, error) {
			if name == filepath.Base(unreadable) {
				return -1, syscall.EACCES
			}
			return syscall.Openat(dirFD, name, flags, mode)
		},
	)
	if !errors.Is(err, syscall.EACCES) {
		t.Fatalf("cleanup error=%v, want permission denied on later candidate", err)
	}
	if !errors.Is(err, syncFailure) {
		t.Fatalf("cleanup error=%v, want joined directory sync failure", err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d want=1 before later candidate error", removed)
	}
	if syncCalls != 1 {
		t.Fatalf("directory sync calls=%d want=1 after partial removal", syncCalls)
	}
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("first stale temp should be unlinked before candidate error: %v", err)
	}
}
