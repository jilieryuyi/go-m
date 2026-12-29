//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"
)

const (
	resourceRecoveryTaskConsumerWALJournalTempPrefixV1 = ".wal-recovery-journal-"
	resourceRecoveryTaskConsumerWALJournalTempSuffixV1 = ".tmp"
	resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 = 24 * time.Hour
)

// cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1 must be called
// while holding the directory's persistent writer lifecycle flock. It removes
// only old, private, single-link regular files created by the journal writer.
func cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(directory string, now time.Time) (int, error) {
	return cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithDirectorySyncV1(directory, now, func(dir *os.File) error {
		return dir.Sync()
	}, nil)
}

// cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithSyncV1 retains the
// path-based sync injection used by recovery fault tests.
func cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithSyncV1(directory string, now time.Time, syncDirectory func(string) error) (int, error) {
	if syncDirectory == nil {
		return 0, fmt.Errorf("WAL journal temp cleanup requires a directory sync function")
	}
	return cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithDirectorySyncV1(directory, now, func(*os.File) error {
		return syncDirectory(directory)
	}, nil)
}

// The directory descriptor pins the directory inode for enumeration, relative
// opens, unlink, and sync. afterOpen is a private fault-test seam for replacing
// the path after the descriptor has been validated.
func cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithDirectorySyncV1(
	directory string,
	now time.Time,
	syncDirectory func(*os.File) error,
	afterOpen func() error,
) (int, error) {
	return cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithOpenatV1(directory, now, syncDirectory, afterOpen, syscall.Openat)
}

// openat is injected only by deterministic fault tests; production always uses syscall.Openat.
func cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithOpenatV1(
	directory string,
	now time.Time,
	syncDirectory func(*os.File) error,
	afterOpen func() error,
	openat func(int, string, int, uint32) (int, error),
) (int, error) {
	if openat == nil {
		return 0, fmt.Errorf("WAL journal temp cleanup requires an openat function")
	}
	fd, err := syscall.Open(directory, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return 0, fmt.Errorf("open WAL directory without following symlinks: %w", err)
	}
	dir := os.NewFile(uintptr(fd), directory)
	defer dir.Close()
	return cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithHandleOpenatV1(dir, now, syncDirectory, afterOpen, openat)
}

// cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithHandleV1 runs
// cleanup against a directory descriptor already pinned by its caller. The
// caller retains ownership of the descriptor for the rest of its transaction.
func cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithHandleV1(
	dir *os.File,
	now time.Time,
	syncDirectory func(*os.File) error,
	afterOpen func() error,
) (int, error) {
	return cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithHandleOpenatV1(dir, now, syncDirectory, afterOpen, syscall.Openat)
}

func cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithHandleOpenatV1(
	dir *os.File,
	now time.Time,
	syncDirectory func(*os.File) error,
	afterOpen func() error,
	openat func(int, string, int, uint32) (int, error),
) (int, error) {
	if dir == nil {
		return 0, fmt.Errorf("WAL journal temp cleanup requires an open directory handle")
	}
	if syncDirectory == nil {
		return 0, fmt.Errorf("WAL journal temp cleanup requires a directory sync function")
	}
	if openat == nil {
		return 0, fmt.Errorf("WAL journal temp cleanup requires an openat function")
	}
	if now.IsZero() {
		return 0, fmt.Errorf("WAL journal temp cleanup requires a non-zero reference time")
	}
	fd := int(dir.Fd())
	dirInfo, err := dir.Stat()
	if err != nil {
		return 0, fmt.Errorf("stat pinned WAL directory: %w", err)
	}
	if !dirInfo.IsDir() {
		return 0, fmt.Errorf("WAL journal temp cleanup directory is not a real directory")
	}
	dirStat, ok := dirInfo.Sys().(*syscall.Stat_t)
	if !ok || dirStat.Uid != uint32(os.Geteuid()) {
		return 0, fmt.Errorf("WAL journal temp cleanup directory has unexpected owner")
	}
	if afterOpen != nil {
		if err := afterOpen(); err != nil {
			return 0, fmt.Errorf("post-open WAL directory test hook: %w", err)
		}
	}

	entries, err := dir.ReadDir(-1)
	if err != nil {
		return 0, fmt.Errorf("read pinned WAL directory for journal temp cleanup: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	removed := 0
	syncAfterPartialRemoval := func(cause error) (int, error) {
		if removed > 0 {
			if syncErr := syncDirectory(dir); syncErr != nil {
				cause = errors.Join(cause, fmt.Errorf("sync pinned WAL directory after partial stale journal temp cleanup: %w", syncErr))
			}
		}
		return removed, cause
	}
	for _, entry := range entries {
		name := entry.Name()
		if len(name) <= len(resourceRecoveryTaskConsumerWALJournalTempPrefixV1)+len(resourceRecoveryTaskConsumerWALJournalTempSuffixV1) ||
			name[:len(resourceRecoveryTaskConsumerWALJournalTempPrefixV1)] != resourceRecoveryTaskConsumerWALJournalTempPrefixV1 ||
			filepath.Ext(name) != resourceRecoveryTaskConsumerWALJournalTempSuffixV1 {
			continue
		}
		fileFD, err := openat(fd, name, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			if err == syscall.ENOENT || err == syscall.ELOOP || err == syscall.ENXIO {
				continue
			}
			return syncAfterPartialRemoval(fmt.Errorf("open WAL journal temp %q relative to pinned directory: %w", name, err))
		}
		file := os.NewFile(uintptr(fileFD), name)
		info, statErr := file.Stat()
		closeErr := file.Close()
		if statErr != nil {
			return syncAfterPartialRemoval(fmt.Errorf("stat opened WAL journal temp %q: %w", name, statErr))
		}
		if closeErr != nil {
			return syncAfterPartialRemoval(fmt.Errorf("close WAL journal temp %q: %w", name, closeErr))
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 ||
			now.Sub(info.ModTime()) < resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 {
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
			continue
		}
		if err := syscall.Unlinkat(fd, name); err != nil {
			if err == syscall.ENOENT {
				continue
			}
			return syncAfterPartialRemoval(fmt.Errorf("unlink stale WAL journal temp %q relative to pinned directory: %w", name, err))
		}
		removed++
	}
	if removed > 0 {
		if err := syncDirectory(dir); err != nil {
			return removed, fmt.Errorf("sync pinned WAL directory after stale journal temp cleanup: %w", err)
		}
	}
	return removed, nil
}
