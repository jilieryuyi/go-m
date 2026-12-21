//go:build linux

package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newWALJournalWriteTestRecordV1(t *testing.T) resourceRecoveryTaskConsumerWALLockRecoveryJournalV1 {
	t.Helper()
	id, err := newResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Nanosecond)
	return resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID:        id,
		CreatedAt:          now,
		PreparedAt:         now,
		UpdatedAt:          now,
		MetadataSHA256:     strings.Repeat("a", 64),
		PID:                os.Getpid(),
		RecordedStartTicks: 1,
		RecordedBootID:     testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:              "prepared",
	}
}

func TestWALRecoveryJournalDirectorySyncFailureLeavesPublishedJournalV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recovery.journal")
	journal := newWALJournalWriteTestRecordV1(t)
	var tempPath string
	ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
	createTemp := ops.CreateTemp
	ops.CreateTemp = func(directory, pattern string) (resourceRecoveryTaskConsumerWALJournalFileV1, error) {
		file, err := createTemp(directory, pattern)
		if err == nil {
			tempPath = file.Name()
		}
		return file, err
	}
	syncFailure := errors.New("injected directory sync failure")
	ops.SyncDirectory = func(string) error { return syncFailure }

	err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, journal, ops)
	if err == nil || !strings.Contains(err.Error(), syncFailure.Error()) {
		t.Fatalf("write error=%v, want directory sync failure", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("journal should remain published after post-rename sync failure: %v", err)
	}
	if tempPath == "" {
		t.Fatal("CreateTemp was not called")
	}
	if _, err := os.Lstat(filepath.Join(dir, filepath.Base(tempPath))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary pathname should have been consumed by rename, stat err=%v", err)
	}
	got, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil {
		t.Fatalf("published journal is unreadable: %v", err)
	}
	if !found {
		t.Fatal("published journal not found after directory sync failure")
	}
	if got.OperationID != journal.OperationID || got.Phase != "prepared" {
		t.Fatalf("published journal identity/phase changed: %+v", got)
	}
}

func TestWALRecoveryJournalRenameFailureRemovesUnpublishedTempV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recovery.journal")
	journal := newWALJournalWriteTestRecordV1(t)
	var tempPath string
	ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
	createTemp := ops.CreateTemp
	ops.CreateTemp = func(directory, pattern string) (resourceRecoveryTaskConsumerWALJournalFileV1, error) {
		file, err := createTemp(directory, pattern)
		if err == nil {
			tempPath = file.Name()
		}
		return file, err
	}
	renameFailure := errors.New("injected rename failure")
	ops.Rename = func(string, string) error { return renameFailure }

	err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, journal, ops)
	if err == nil || !strings.Contains(err.Error(), renameFailure.Error()) {
		t.Fatalf("write error=%v, want rename failure", err)
	}
	if tempPath == "" {
		t.Fatal("CreateTemp was not called")
	}
	if _, err := os.Lstat(filepath.Join(dir, filepath.Base(tempPath))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unpublished temp was not cleaned up: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("journal path should not exist after failed rename: %v", err)
	}
}

func TestWALRecoveryJournalReportsUnpublishedTempCleanupFailureV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recovery.journal")
	journal := newWALJournalWriteTestRecordV1(t)
	var tempPath string
	ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
	createTemp := ops.CreateTemp
	ops.CreateTemp = func(directory, pattern string) (resourceRecoveryTaskConsumerWALJournalFileV1, error) {
		file, err := createTemp(directory, pattern)
		if err == nil {
			tempPath = file.Name()
		}
		return file, err
	}
	renameFailure := errors.New("injected rename failure")
	removeFailure := errors.New("injected temp cleanup failure")
	ops.Rename = func(string, string) error { return renameFailure }
	ops.Remove = func(string) error { return removeFailure }

	err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, journal, ops)
	if !errors.Is(err, renameFailure) {
		t.Fatalf("write error=%v, want rename failure", err)
	}
	if !errors.Is(err, removeFailure) {
		t.Fatalf("write error=%v, want cleanup failure to be joined", err)
	}
	if tempPath == "" {
		t.Fatal("CreateTemp was not called")
	}
	if _, statErr := os.Lstat(filepath.Join(dir, filepath.Base(tempPath))); statErr != nil {
		t.Fatalf("injected cleanup failure should leave temp available for recovery: %v", statErr)
	}
	if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("journal path should not exist after failed rename: %v", statErr)
	}
}

func TestWALRecoveryJournalPublicationStaysInPinnedDirectoryAfterReplacementV1(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "wal")
	moved := filepath.Join(root, "wal-original")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "recovery.journal")
	journal := newWALJournalWriteTestRecordV1(t)
	ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
	createTemp := ops.CreateTemp
	replaced := false
	ops.CreateTemp = func(pinnedDirectory, pattern string) (resourceRecoveryTaskConsumerWALJournalFileV1, error) {
		if !replaced {
			if err := os.Rename(dir, moved); err != nil {
				return nil, err
			}
			if err := os.Mkdir(dir, 0700); err != nil {
				return nil, err
			}
			replaced = true
		}
		return createTemp(pinnedDirectory, pattern)
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, journal, ops); err != nil {
		t.Fatalf("publish journal after parent replacement: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(moved, "recovery.journal")); err != nil {
		t.Fatalf("journal was not published into pinned original directory: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "recovery.journal")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replacement directory unexpectedly received journal: %v", err)
	}
	got, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(filepath.Join(moved, "recovery.journal"))
	if err != nil || !found {
		t.Fatalf("read journal from pinned directory: found=%v err=%v", found, err)
	}
	if got.OperationID != journal.OperationID {
		t.Fatalf("operation ID=%q want %q", got.OperationID, journal.OperationID)
	}
}
