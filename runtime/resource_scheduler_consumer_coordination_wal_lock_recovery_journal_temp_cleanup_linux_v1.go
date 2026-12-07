//go:build linux

package runtime

import (
	"fmt"
	"os"
	"path/filepath"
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
// Recent files are retained because their writer may still be active.
func cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(directory string, now time.Time) (int, error) {
	return cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithSyncV1(directory, now, syncResourceRecoveryTaskConsumerWALDirectoryV1)
}

// cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithSyncV1 keeps the
// directory durability boundary injectable for recovery fault tests.
func cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithSyncV1(directory string, now time.Time, syncDirectory func(string) error) (int, error) {
	if syncDirectory == nil {
		return 0, fmt.Errorf("WAL journal temp cleanup requires a directory sync function")
	}
	if now.IsZero() { return 0, fmt.Errorf("WAL journal temp cleanup requires a non-zero reference time") }
	dirInfo, err := os.Lstat(directory)
	if err != nil { return 0, fmt.Errorf("stat WAL directory for journal temp cleanup: %w", err) }
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 { return 0, fmt.Errorf("WAL journal temp cleanup directory is not a real directory") }
	dirStat, ok := dirInfo.Sys().(*syscall.Stat_t)
	if !ok || dirStat.Uid != uint32(os.Geteuid()) { return 0, fmt.Errorf("WAL journal temp cleanup directory has unexpected owner") }

	entries, err := os.ReadDir(directory)
	if err != nil { return 0, fmt.Errorf("read WAL directory for journal temp cleanup: %w", err) }
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if len(name) <= len(resourceRecoveryTaskConsumerWALJournalTempPrefixV1)+len(resourceRecoveryTaskConsumerWALJournalTempSuffixV1) ||
			name[:len(resourceRecoveryTaskConsumerWALJournalTempPrefixV1)] != resourceRecoveryTaskConsumerWALJournalTempPrefixV1 ||
			filepath.Ext(name) != resourceRecoveryTaskConsumerWALJournalTempSuffixV1 { continue }
		path := filepath.Join(directory, name)
		before, err := os.Lstat(path)
		if os.IsNotExist(err) { continue }
		if err != nil { return removed, fmt.Errorf("inspect WAL journal temp %q: %w", name, err) }
		if !before.Mode().IsRegular() || before.Mode().Perm() != 0600 || now.Sub(before.ModTime()) < resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 { continue }
		beforeStat, ok := before.Sys().(*syscall.Stat_t)
		if !ok || beforeStat.Uid != uint32(os.Geteuid()) || beforeStat.Nlink != 1 { continue }

		fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if err != nil {
			if err == syscall.ENOENT || err == syscall.ELOOP { continue }
			return removed, fmt.Errorf("open WAL journal temp %q without following symlinks: %w", name, err)
		}
		file := os.NewFile(uintptr(fd), path)
		opened, statErr := file.Stat()
		closeErr := file.Close()
		if statErr != nil { return removed, fmt.Errorf("stat opened WAL journal temp %q: %w", name, statErr) }
		if closeErr != nil { return removed, fmt.Errorf("close WAL journal temp %q: %w", name, closeErr) }
		if !os.SameFile(before, opened) { continue }
		current, err := os.Lstat(path)
		if os.IsNotExist(err) { continue }
		if err != nil { return removed, fmt.Errorf("recheck WAL journal temp %q: %w", name, err) }
		if !os.SameFile(opened, current) { continue }
		if err := os.Remove(path); err != nil {
			if os.IsNotExist(err) { continue }
			return removed, fmt.Errorf("remove stale WAL journal temp %q: %w", name, err)
		}
		removed++
	}
	if removed > 0 {
		if err := syncDirectory(directory); err != nil {
			return removed, fmt.Errorf("sync WAL directory after stale journal temp cleanup: %w", err)
		}
	}
	return removed, nil
}
