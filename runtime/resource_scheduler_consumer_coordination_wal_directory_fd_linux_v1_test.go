//go:build linux

package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestWALDirectoryHandleOpensEntryRelativeToPinnedDirectoryV1(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "wal")
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	path := filepath.Join(dir, "evidence")
	if err := os.WriteFile(path, []byte("evidence"), 0600); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	pinned, err := os.Lstat(path)
	if err != nil { t.Fatal(err) }

	// Rename and replace the directory pathname. The open directory descriptor
	// must continue to address the original directory inode.
	moved := filepath.Join(root, "wal-moved")
	if err := os.Rename(dir, moved); err != nil { t.Fatal(err) }
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "evidence"), []byte("replacement"), 0600); err != nil { t.Fatal(err) }

	file, err := handle.openRegularFile("evidence", pinned)
	if err != nil { t.Fatal(err) }
	defer file.Close()
	got, err := os.ReadFile(filepath.Join(moved, "evidence"))
	if err != nil { t.Fatal(err) }
	if string(got) != "evidence" { t.Fatalf("pinned directory resolved replacement: %q", got) }
}

func TestWALDirectoryHandleRejectsSymlinkAndTraversalV1(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("target"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	for _, name := range []string{"link", "../target", ".", ""} {
		if file, err := handle.openRegularFile(name, nil); err == nil {
			_ = file.Close()
			t.Errorf("accepted unsafe directory entry %q", name)
		}
	}
}

func TestWALDirectoryHandleRejectsUnexpectedInodeV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "evidence")
	if err := os.WriteFile(path, []byte("first"), 0600); err != nil { t.Fatal(err) }
	expected, err := os.Lstat(path)
	if err != nil { t.Fatal(err) }
	// Keep the original inode alive so the filesystem cannot immediately
	// recycle its inode number for the replacement created below.
	original, err := os.Open(path)
	if err != nil { t.Fatal(err) }
	defer original.Close()
	if err := os.Remove(path); err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, []byte("second"), 0600); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if file, err := handle.openRegularFile("evidence", expected); err == nil {
		_ = file.Close()
		t.Fatal("accepted a replacement inode")
	}
}

func TestWALDirectoryHandleRejectsFIFOWithoutBlockingV1(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0600); err != nil { t.Fatal(err) }
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if file, err := handle.openRegularFile("pipe", nil); err == nil {
		_ = file.Close()
		t.Fatal("accepted a FIFO as regular WAL evidence")
	}
}

func TestWALDirectoryHandleSyncUsesPinnedDescriptorV1(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "wal")
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	moved := filepath.Join(root, "wal-moved")
	if err := os.Rename(dir, moved); err != nil { t.Fatal(err) }
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	if err := handle.sync(); err != nil { t.Fatalf("sync pinned directory: %v", err) }
}

func TestWALDirectoryHandleExchangesEntriesAtomicallyV1(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	if err := os.WriteFile(first, []byte("one"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(second, []byte("two"), 0600); err != nil { t.Fatal(err) }
	firstInfo, err := os.Lstat(first)
	if err != nil { t.Fatal(err) }
	secondInfo, err := os.Lstat(second)
	if err != nil { t.Fatal(err) }
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if err := handle.exchangeEntries("first", "second"); err != nil { t.Fatal(err) }
	gotFirst, err := os.Lstat(first)
	if err != nil { t.Fatal(err) }
	gotSecond, err := os.Lstat(second)
	if err != nil { t.Fatal(err) }
	if !os.SameFile(firstInfo, gotSecond) || !os.SameFile(secondInfo, gotFirst) {
		t.Fatal("directory entries were not exchanged")
	}
}

func TestWALDirectoryHandleExchangeRejectsUnsafeNamesV1(t *testing.T) {
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer handle.close()
	for _, pair := range [][2]string{{"../outside", "safe"}, {"same", "same"}, {"", "safe"}, {".", "safe"}} {
		if err := handle.exchangeEntries(pair[0], pair[1]); err == nil {
			t.Errorf("accepted unsafe exchange names %q and %q", pair[0], pair[1])
		}
	}
}


func TestWALDirectoryHandleVerifiedExchangeChecksBothInodesV1(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	if err := os.WriteFile(first, []byte("one"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(second, []byte("two"), 0600); err != nil { t.Fatal(err) }
	firstInfo, err := os.Lstat(first)
	if err != nil { t.Fatal(err) }
	secondInfo, err := os.Lstat(second)
	if err != nil { t.Fatal(err) }
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if err := handle.exchangeEntriesVerified("first", "second", firstInfo, secondInfo); err != nil { t.Fatal(err) }
	gotFirst, err := os.Lstat(first)
	if err != nil { t.Fatal(err) }
	gotSecond, err := os.Lstat(second)
	if err != nil { t.Fatal(err) }
	if !os.SameFile(secondInfo, gotFirst) || !os.SameFile(firstInfo, gotSecond) {
		t.Fatal("verified exchange postcondition did not hold")
	}
}

func TestWALDirectoryHandleVerifiedExchangeRejectsPreexistingReplacementV1(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	if err := os.WriteFile(first, []byte("expected"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(second, []byte("other"), 0600); err != nil { t.Fatal(err) }
	expectedFirst, err := os.Lstat(first)
	if err != nil { t.Fatal(err) }
	// Retain the original inode across unlink so a replacement cannot reuse
	// its inode number and make the identity check nondeterministic.
	originalFirst, err := os.Open(first)
	if err != nil { t.Fatal(err) }
	defer originalFirst.Close()
	expectedSecond, err := os.Lstat(second)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(first); err != nil { t.Fatal(err) }
	if err := os.WriteFile(first, []byte("replacement"), 0600); err != nil { t.Fatal(err) }
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if err := handle.exchangeEntriesVerified("first", "second", expectedFirst, expectedSecond); err == nil {
		t.Fatal("verified exchange accepted a replaced first entry")
	}
	gotSecond, err := os.Lstat(second)
	if err != nil { t.Fatal(err) }
	if !os.SameFile(expectedSecond, gotSecond) {
		t.Fatal("precondition failure modified the second entry")
	}
}


func TestWALDirectoryHandlesSerializeCooperatingMutatorsV1(t *testing.T) {
	dir := t.TempDir()
	first, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer first.close()
	second, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer second.close()

	if err := first.tryLockExclusive(); err != nil { t.Fatalf("first handle lock: %v", err) }
	if err := second.tryLockExclusive(); err == nil {
		_ = second.unlockExclusive()
		t.Fatal("second independent handle acquired an already-held directory lock")
	}
	if err := first.unlockExclusive(); err != nil { t.Fatal(err) }
	if err := second.tryLockExclusive(); err != nil {
		t.Fatalf("second handle could not acquire released directory lock: %v", err)
	}
	if err := second.unlockExclusive(); err != nil { t.Fatal(err) }
}

func TestWALVerifiedExchangeReleasesDirectoryLockAfterPreconditionFailureV1(t *testing.T) {
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "first")
	secondPath := filepath.Join(dir, "second")
	if err := os.WriteFile(firstPath, []byte("first"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(secondPath, []byte("second"), 0600); err != nil { t.Fatal(err) }
	expectedFirst, err := os.Lstat(firstPath)
	if err != nil { t.Fatal(err) }
	// Keep the original inode allocated while replacing its directory entry.
	originalFirst, err := os.Open(firstPath)
	if err != nil { t.Fatal(err) }
	defer originalFirst.Close()
	expectedSecond, err := os.Lstat(secondPath)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(firstPath); err != nil { t.Fatal(err) }
	if err := os.WriteFile(firstPath, []byte("replacement"), 0600); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if err := handle.exchangeEntriesVerified("first", "second", expectedFirst, expectedSecond); err == nil {
		t.Fatal("expected precondition failure")
	}
	if err := handle.tryLockExclusive(); err != nil {
		t.Fatalf("verified exchange leaked its directory lock: %v", err)
	}
	if err := handle.unlockExclusive(); err != nil { t.Fatal(err) }
}


func TestWALDirectoryHandleValidatesPinnedDirectoryOwnershipV1(t *testing.T) {
	dir := t.TempDir()
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()

	if err := handle.validatePrivateDirectory(uint32(os.Geteuid())); err != nil {
		t.Fatalf("current owner should be accepted: %v", err)
	}
	if err := handle.validatePrivateDirectory(^uint32(0)); err == nil {
		t.Fatal("accepted a directory with an unexpected owner")
	}
}

func TestWALDirectoryHandleRejectsGroupWritableDirectoryV1(t *testing.T) {
	dir := t.TempDir()
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()

	if err := os.Chmod(dir, 0770); err != nil { t.Fatal(err) }
	if err := handle.validatePrivateDirectory(uint32(os.Geteuid())); err == nil {
		t.Fatal("accepted a group-writable WAL directory")
	}
}

func TestWALVerifiedExchangeRejectsWritableDirectoryBeforeMutationV1(t *testing.T) {
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "first")
	secondPath := filepath.Join(dir, "second")
	if err := os.WriteFile(firstPath, []byte("first"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(secondPath, []byte("second"), 0600); err != nil { t.Fatal(err) }
	firstInfo, err := os.Lstat(firstPath)
	if err != nil { t.Fatal(err) }
	secondInfo, err := os.Lstat(secondPath)
	if err != nil { t.Fatal(err) }
	if err := os.Chmod(dir, 0777); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if err := handle.exchangeEntriesVerified("first", "second", firstInfo, secondInfo); err == nil {
		t.Fatal("verified exchange accepted a world-writable WAL directory")
	}
	gotFirst, err := os.Lstat(firstPath)
	if err != nil { t.Fatal(err) }
	if !os.SameFile(firstInfo, gotFirst) {
		t.Fatal("directory policy failure modified the first entry")
	}
}


func TestWALDirectoryHandleRemovesEmptyChildRelativeToPinnedParentV1(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "wal")
	if err := os.Mkdir(parent, 0700); err != nil { t.Fatal(err) }
	child := filepath.Join(parent, "quarantine")
	if err := os.Mkdir(child, 0700); err != nil { t.Fatal(err) }
	expected, err := os.Lstat(child)
	if err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(parent)
	if err != nil { t.Fatal(err) }
	defer handle.close()

	// Replace the parent pathname after pinning it. The operation must retire
	// the expected child in the original directory, not the replacement tree.
	moved := filepath.Join(root, "wal-moved")
	if err := os.Rename(parent, moved); err != nil { t.Fatal(err) }
	if err := os.Mkdir(parent, 0700); err != nil { t.Fatal(err) }
	replacement := filepath.Join(parent, "quarantine")
	if err := os.Mkdir(replacement, 0700); err != nil { t.Fatal(err) }

	if err := handle.removeEmptyDirectory("quarantine", expected); err != nil {
		t.Fatalf("remove pinned empty child directory: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(moved, "quarantine")); !os.IsNotExist(err) {
		t.Fatalf("original empty quarantine directory remains: %v", err)
	}
	if info, err := os.Lstat(replacement); err != nil || !info.IsDir() {
		t.Fatalf("replacement quarantine directory was modified: info=%v err=%v", info, err)
	}
}

func TestWALDirectoryHandlePreservesReplacedChildDirectoryV1(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "quarantine")
	if err := os.Mkdir(child, 0700); err != nil { t.Fatal(err) }
	expected, err := os.Lstat(child)
	if err != nil { t.Fatal(err) }
	original, err := os.Open(child)
	if err != nil { t.Fatal(err) }
	defer original.Close()

	if err := os.Remove(child); err != nil { t.Fatal(err) }
	if err := os.Mkdir(child, 0700); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(parent)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if err := handle.removeEmptyDirectory("quarantine", expected); err == nil {
		t.Fatal("removed a replacement quarantine directory")
	}
	if info, err := os.Lstat(child); err != nil || !info.IsDir() {
		t.Fatalf("replacement directory was not preserved: info=%v err=%v", info, err)
	}
}

func TestWALDirectoryHandleRefusesNonEmptyChildDirectoryRemovalV1(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "quarantine")
	if err := os.Mkdir(child, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(child, "evidence"), []byte("keep"), 0600); err != nil { t.Fatal(err) }
	expected, err := os.Lstat(child)
	if err != nil { t.Fatal(err) }
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(parent)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if err := handle.removeEmptyDirectory("quarantine", expected); err == nil {
		t.Fatal("removed a non-empty quarantine directory")
	}
	if _, err := os.Lstat(filepath.Join(child, "evidence")); err != nil {
		t.Fatalf("non-empty quarantine evidence was modified: %v", err)
	}
}


func TestWALDirectoryHandleReportsAmbiguousStateAfterRetirementSyncFailureV1(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "quarantine")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(child)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.close()

	syncErr := errors.New("injected pinned parent sync failure")
	err = handle.removeEmptyDirectoryWithSync("quarantine", expected, func() error {
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("expected injected parent sync error, got %v", err)
	}
	if !strings.Contains(err.Error(), "recovery state is ambiguous") {
		t.Fatalf("expected explicit ambiguous-state error, got %v", err)
	}
	if _, statErr := os.Lstat(child); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("directory unlink should remain visible after sync failure: %v", statErr)
	}
}


func TestWALQuarantineRetirementAdapterSyncsPinnedParentAfterPathReplacementV1(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "wal")
	movedParent := filepath.Join(root, "wal-original")
	child := filepath.Join(parent, ".wal-retention-quarantine-pinned")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(child)
	if err != nil {
		t.Fatal(err)
	}

	swapped := false
	syncWithReplacement := func(path string) error {
		if path != parent || swapped {
			t.Fatalf("unexpected parent sync path %q or repeated call", path)
		}
		swapped = true
		if err := os.Rename(parent, movedParent); err != nil {
			return err
		}
		return os.Mkdir(parent, 0700)
	}
	if err := removeWALRetentionQuarantineDirectoryAtV1(child, expected, syncWithReplacement); err != nil {
		t.Fatalf("retire quarantine through pinned parent: %v", err)
	}
	if !swapped {
		t.Fatal("injected sync barrier was not called")
	}
	if _, err := os.Lstat(filepath.Join(movedParent, filepath.Base(child))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("child was not removed from the pinned original parent: %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("replacement parent was unexpectedly modified: %v", entries)
	}
}


func TestWALQuarantineRetirementAdapterAttemptsPinnedSyncAfterPathSyncFailureV1(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "wal")
	movedParent := filepath.Join(root, "wal-original")
	child := filepath.Join(parent, ".wal-retention-quarantine-sync-error")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(child)
	if err != nil {
		t.Fatal(err)
	}

	pathSyncErr := errors.New("injected path-based parent sync failure")
	syncWithReplacementAndFailure := func(path string) error {
		if path != parent {
			t.Fatalf("unexpected parent sync path %q", path)
		}
		if err := os.Rename(parent, movedParent); err != nil {
			return err
		}
		if err := os.Mkdir(parent, 0700); err != nil {
			return err
		}
		return pathSyncErr
	}
	err = removeWALRetentionQuarantineDirectoryAtV1(child, expected, syncWithReplacementAndFailure)
	if !errors.Is(err, pathSyncErr) {
		t.Fatalf("expected path sync error to remain observable, got %v", err)
	}
	if !strings.Contains(err.Error(), "recovery state is ambiguous") {
		t.Fatalf("expected ambiguous recovery state, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(movedParent, filepath.Base(child))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected unlink in pinned original parent despite path sync error: %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("replacement parent should remain untouched: entries=%v err=%v", entries, err)
	}
}


func TestWALDirectoryHandleJoinsUnlockFailureWithRetirementSyncErrorV1(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "quarantine")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(child)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(parent)
	if err != nil {
		t.Fatal(err)
	}
	// Closing the pinned parent from the injected barrier forces the deferred
	// unlock to fail after the primary durability error has already occurred.
	// This verifies errors.Join retains both independently observable failures.
	syncErr := errors.New("injected retirement sync failure")
	err = handle.removeEmptyDirectoryWithSync("quarantine", expected, func() error {
		if closeErr := handle.file.Close(); closeErr != nil {
			t.Fatalf("close pinned parent at injected barrier: %v", closeErr)
		}
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("primary sync error was lost: %v", err)
	}
	if !strings.Contains(err.Error(), "release WAL directory recovery lock") {
		t.Fatalf("secondary unlock failure was lost: %v", err)
	}
	if !strings.Contains(err.Error(), "recovery state is ambiguous") {
		t.Fatalf("primary ambiguous-state diagnostic was lost: %v", err)
	}
	if _, statErr := os.Lstat(child); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("directory unlink should remain visible after sync failure: %v", statErr)
	}
}


func TestWALDirectoryRetirementRetriesPinnedParentSyncWhenChildIsAlreadyAbsentV1(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "quarantine")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(child)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.close()

	syncCalls := 0
	syncErr := errors.New("injected retry parent sync failure")
	err = handle.removeEmptyDirectoryWithSync("quarantine", expected, func() error {
		syncCalls++
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("expected retry sync error, got %v", err)
	}
	if syncCalls != 1 {
		t.Fatalf("expected one retry sync attempt, got %d", syncCalls)
	}

	err = handle.removeEmptyDirectoryWithSync("quarantine", expected, func() error {
		syncCalls++
		return nil
	})
	if err != nil {
		t.Fatalf("retry after already-absent quarantine directory: %v", err)
	}
	if syncCalls != 2 {
		t.Fatalf("expected second pinned-parent sync attempt, got %d", syncCalls)
	}
}

func TestWALDirectoryRetirementRejectsMissingSyncOperationBeforeMutationV1(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "quarantine")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(child)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.close()

	if err := handle.removeEmptyDirectoryWithSync("quarantine", expected, nil); err == nil {
		t.Fatal("accepted a nil parent sync operation")
	}
	if info, err := os.Lstat(child); err != nil || !os.SameFile(expected, info) {
		t.Fatalf("nil sync operation must be rejected before mutation: info=%v err=%v", info, err)
	}
}


func TestWALQuarantineRetirementAdapterRetriesSyncWhenChildIsAlreadyAbsentV1(t *testing.T) {
	t.Run("successful parent sync", func(t *testing.T) {
		parent := t.TempDir()
		child := filepath.Join(parent, "quarantine")
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		expected, err := os.Lstat(child)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(child); err != nil {
			t.Fatal(err)
		}

		syncCalls := 0
		err = removeWALRetentionQuarantineDirectoryAtV1(child, expected, func(path string) error {
			syncCalls++
			if path != parent {
				t.Fatalf("unexpected parent sync path %q", path)
			}
			return syncResourceRecoveryTaskConsumerWALDirectoryV1(path)
		})
		if err != nil {
			t.Fatalf("retry retirement after prior unlink: %v", err)
		}
		if syncCalls != 1 {
			t.Fatalf("expected one injected parent sync, got %d", syncCalls)
		}
	})

	t.Run("failed path sync remains ambiguous", func(t *testing.T) {
		root := t.TempDir()
		parent := filepath.Join(root, "wal")
		movedParent := filepath.Join(root, "wal-original")
		child := filepath.Join(parent, "quarantine")
		if err := os.Mkdir(parent, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		expected, err := os.Lstat(child)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(child); err != nil {
			t.Fatal(err)
		}

		pathSyncErr := errors.New("injected absent-child path sync failure")
		syncCalls := 0
		err = removeWALRetentionQuarantineDirectoryAtV1(child, expected, func(path string) error {
			syncCalls++
			if path != parent {
				t.Fatalf("unexpected parent sync path %q", path)
			}
			if err := os.Rename(parent, movedParent); err != nil {
				return err
			}
			if err := os.Mkdir(parent, 0700); err != nil {
				return err
			}
			return pathSyncErr
		})
		if !errors.Is(err, pathSyncErr) {
			t.Fatalf("expected injected path sync error, got %v", err)
		}
		if !strings.Contains(err.Error(), "recovery state is ambiguous") {
			t.Fatalf("expected ambiguous durability diagnostic, got %v", err)
		}
		if syncCalls != 1 {
			t.Fatalf("expected one injected path sync, got %d", syncCalls)
		}
		entries, readErr := os.ReadDir(parent)
		if readErr != nil || len(entries) != 0 {
			t.Fatalf("replacement parent should remain untouched: entries=%v err=%v", entries, readErr)
		}
		if _, statErr := os.Stat(movedParent); statErr != nil {
			t.Fatalf("pinned original parent should remain available for descriptor sync: %v", statErr)
		}
	})
}


func TestWALDirectoryHandleVerifiedExchangeJoinsUnlockFailureWithSyncErrorV1(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	if err := os.WriteFile(first, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	firstInfo, err := os.Lstat(first)
	if err != nil {
		t.Fatal(err)
	}
	secondInfo, err := os.Lstat(second)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil {
		t.Fatal(err)
	}

	syncErr := errors.New("injected verified exchange sync failure")
	err = handle.exchangeEntriesVerifiedWithSync("first", "second", firstInfo, secondInfo, func() error {
		if closeErr := handle.file.Close(); closeErr != nil {
			t.Fatalf("close pinned parent at sync barrier: %v", closeErr)
		}
		handle.file = nil
		return syncErr
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("primary exchange sync error was lost: %v", err)
	}
	if !strings.Contains(err.Error(), "release WAL directory recovery lock after verified exchange") {
		t.Fatalf("secondary unlock error was lost: %v", err)
	}
	if !strings.Contains(err.Error(), "recovery state is ambiguous") {
		t.Fatalf("ambiguous exchange diagnostic was lost: %v", err)
	}
	gotFirst, statErr := os.Lstat(first)
	if statErr != nil {
		t.Fatal(statErr)
	}
	gotSecond, statErr := os.Lstat(second)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if !os.SameFile(secondInfo, gotFirst) || !os.SameFile(firstInfo, gotSecond) {
		t.Fatal("exchange should remain visible after its ambiguous sync failure")
	}
}
