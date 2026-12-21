//go:build linux

package runtime

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func recoverFileResourceRecoveryTaskConsumerWALLockPlatformV1(
	path string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
) (string, error) {
	return recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, expected, readResourceRecoveryTaskConsumerWALProcessIdentityV1)
}

func recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(
	path string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
	readIdentity resourceRecoveryTaskConsumerWALProcessIdentityReaderV1,
) (string, error) {
	return recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1(path, expected, readIdentity, syncResourceRecoveryTaskConsumerWALDirectoryV1, resourceRecoveryTaskConsumerWALRecoveryHooksV1{SyncPinnedDirectory: func(dir *os.File) error { return dir.Sync() }})
}

type resourceRecoveryTaskConsumerWALRecoveryHooksV1 struct {
	AfterDirectoryPin   func() error
	AfterQuarantineLink func(string) error
	AfterOriginalUnlink func(string) error
	SyncPinnedDirectory func(*os.File) error
}

func recoverFileResourceRecoveryTaskConsumerWALLockWithReaderAndSyncV1(
	path string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
	readIdentity resourceRecoveryTaskConsumerWALProcessIdentityReaderV1,
	syncDirectory func(string) error,
) (string, error) {
	return recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1(path, expected, readIdentity, syncDirectory, resourceRecoveryTaskConsumerWALRecoveryHooksV1{})
}

func recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1(
	path string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
	readIdentity resourceRecoveryTaskConsumerWALProcessIdentityReaderV1,
	syncDirectory func(string) error,
	hooks resourceRecoveryTaskConsumerWALRecoveryHooksV1,
) (quarantinePath string, retErr error) {
	if path == "" {
		return "", fmt.Errorf("WAL lock path must not be empty")
	}
	if readIdentity == nil {
		return "", fmt.Errorf("WAL process identity reader must not be nil")
	}
	if syncDirectory == nil {
		return "", fmt.Errorf("WAL recovery directory sync function must not be nil")
	}
	if expected.PID <= 0 || expected.RecordedStartTicks == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(expected.RecordedBootID) || !validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(expected.MetadataSHA256) {
		return "", fmt.Errorf("expected WAL lock report is incomplete; obtain it from InspectResourceRecoveryTaskConsumerWALLockOwnerV1")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve WAL lock path: %w", err)
	}
	directory := filepath.Dir(absolute)
	originalDirectory := directory
	// Pin the recovery parent before acquiring the lifecycle gate. Once the
	// gate is held, verify that its path still names this exact inode so the
	// gate and all descriptor-relative recovery work protect the same directory.
	initialDirectory, err := os.Lstat(directory)
	if err != nil {
		return "", fmt.Errorf("stat WAL recovery directory before pinning: %w", err)
	}
	directoryHandle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(directory)
	if err != nil {
		return "", fmt.Errorf("pin WAL recovery directory: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, directoryHandle.close()) }()
	if !os.SameFile(initialDirectory, directoryHandle.info) {
		return "", fmt.Errorf("WAL recovery directory changed while pinning")
	}
	releaseGate, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateWithDirectoryHandleV1(directoryHandle)
	if err != nil {
		return "", fmt.Errorf("acquire WAL writer lifecycle gate for pinned recovery directory: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, releaseGate()) }()
	if hooks.AfterDirectoryPin != nil {
		if err := hooks.AfterDirectoryPin(); err != nil {
			return "", fmt.Errorf("after pin WAL recovery directory hook: %w", err)
		}
	}
	cleanupSync := hooks.SyncPinnedDirectory
	if cleanupSync == nil {
		cleanupSync = func(*os.File) error { return syncDirectory(originalDirectory) }
	}
	if _, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsWithHandleV1(
		directoryHandle.file, time.Now().UTC(), cleanupSync, nil,
	); err != nil {
		return "", fmt.Errorf("clean stale WAL recovery journal temp files: %w", err)
	}
	directory = filepath.Join("/proc/self/fd", fmt.Sprint(directoryHandle.file.Fd()))
	absolute = filepath.Join(directory, filepath.Base(absolute))

	resultPath := func(path string) string {
		if path == "" {
			return ""
		}
		return filepath.Join(originalDirectory, filepath.Base(path))
	}
	validateOriginalDirectoryPath := func() error {
		currentDirectory, statErr := os.Lstat(originalDirectory)
		if statErr != nil {
			return fmt.Errorf("WAL recovery directory pathname changed during transaction: %w; pinned recovery evidence remains in the original directory", statErr)
		}
		if !os.SameFile(directoryHandle.info, currentDirectory) {
			return fmt.Errorf("WAL recovery directory pathname changed during transaction; pinned recovery evidence remains in the original directory")
		}
		return nil
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(absolute, expected.MetadataSHA256)
	journal, journalFound, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		return "", fmt.Errorf("read WAL recovery journal: %w", err)
	}
	if journalFound {
		if journal.MetadataSHA256 != expected.MetadataSHA256 || journal.PID != expected.PID ||
			journal.RecordedStartTicks != expected.RecordedStartTicks || journal.RecordedBootID != expected.RecordedBootID {
			return "", fmt.Errorf("WAL recovery journal identity does not match requested lock")
		}
		if journal.Version == resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1 {
			journal, err = migrateResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journal)
			if err != nil {
				return "", err
			}
			if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
				return "", fmt.Errorf("persist migrated WAL recovery journal: %w", err)
			}
		}
	} else {
		operationID, idErr := newResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1()
		if idErr != nil {
			return "", idErr
		}
		now := time.Now().UTC()
		journal = resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
			Version            : resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
			OperationID        : operationID,
			CreatedAt          : now,
			UpdatedAt          : now,
			PreparedAt         : now,
			MetadataSHA256     : expected.MetadataSHA256,
			PID                : expected.PID,
			RecordedStartTicks : expected.RecordedStartTicks,
			RecordedBootID     : expected.RecordedBootID,
			Phase              : "prepared",
		}
		if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
			return "", fmt.Errorf("persist WAL recovery intent: %w", err)
		}
	}

	first, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(absolute, readIdentity)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if journal.Phase == "prepared" {
				return "", fmt.Errorf("WAL recovery journal says prepared but original lock and quarantine evidence are inconsistent")
			}
			quarantine, resumeErr := resumeResourceRecoveryTaskConsumerWALLockQuarantineV1(absolute, expected, readIdentity, syncDirectory)
			if resumeErr != nil {
				return resultPath(quarantine), resumeErr
			}
			if journal.QuarantineName != "" && journal.QuarantineName != filepath.Base(quarantine) {
				return resultPath(quarantine), fmt.Errorf("resumed quarantine path does not match recovery journal")
			}
			journal.Phase = "complete"
			journal.QuarantineName = filepath.Base(quarantine)
			if journal.OriginalRemovedAt.IsZero() {
				journal.OriginalRemovedAt = time.Now().UTC()
			}
			if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
				return resultPath(quarantine), fmt.Errorf("persist completed WAL recovery journal: %w", err)
			}
			if err := validateOriginalDirectoryPath(); err != nil {
				return resultPath(quarantine), err
			}
			return resultPath(quarantine), nil
		}
		return "", fmt.Errorf("reinspect WAL lock under lifecycle gate: %w", err)
	}
	if journal.Phase == "original-removed" || journal.Phase == "complete" {
		return "", fmt.Errorf("WAL recovery journal phase %q conflicts with an existing original lock", journal.Phase)
	}
	if !sameResourceRecoveryTaskConsumerWALLockOwnerReportV1(first, expected) {
		return "", fmt.Errorf("WAL lock metadata or owner state changed since inspection")
	}
	switch first.State {
	case ResourceRecoveryTaskConsumerWALLockOwnerExitedV1,
		ResourceRecoveryTaskConsumerWALLockOwnerPIDReusedV1,
		ResourceRecoveryTaskConsumerWALLockOwnerBootMismatchV1:
	default:
		return "", fmt.Errorf("%w: state=%q", ErrResourceRecoveryTaskConsumerWALLockRecoveryNotStaleV1, first.State)
	}

	fd, err := syscall.Open(absolute, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", fmt.Errorf("open pinned WAL lock for recovery: %w", err)
	}
	file := os.NewFile(uintptr(fd), absolute)
	defer func() { retErr = errors.Join(retErr, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("stat pinned WAL lock: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("WAL lock is not a regular file")
	}
	lockStat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || lockStat.Uid != uint32(os.Geteuid()) || lockStat.Nlink < 1 {
		return "", fmt.Errorf("WAL lock must be owned by the effective user and have at least one link")
	}
	if info.Mode().Perm() != 0600 {
		return "", fmt.Errorf("WAL lock permissions must be 0600")
	}
	current, err := os.Lstat(absolute)
	if err != nil || !os.SameFile(info, current) {
		if err != nil {
			return "", fmt.Errorf("verify WAL lock path before recovery: %w", err)
		}
		return "", fmt.Errorf("WAL lock path changed while pinning")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil {
		return "", fmt.Errorf("read pinned WAL lock metadata: %w", err)
	}
	if len(raw) > 4096 {
		return "", fmt.Errorf("WAL lock metadata exceeds 4 KiB")
	}
	pinnedDigest := resourceRecoveryTaskConsumerWALLockMetadataDigestV1(raw)
	if pinnedDigest != expected.MetadataSHA256 {
		return "", fmt.Errorf("pinned WAL lock metadata differs from inspected metadata")
	}

	second, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(absolute, readIdentity)
	if err != nil {
		return "", fmt.Errorf("revalidate WAL lock owner before quarantine: %w", err)
	}
	if !sameResourceRecoveryTaskConsumerWALLockOwnerReportV1(second, expected) {
		return "", fmt.Errorf("WAL lock owner changed during recovery validation")
	}
	current, err = os.Lstat(absolute)
	if err != nil || !os.SameFile(info, current) {
		if err != nil {
			return "", fmt.Errorf("revalidate WAL lock inode before quarantine: %w", err)
		}
		return "", fmt.Errorf("WAL lock inode changed before quarantine")
	}

	quarantinePath, err = findResourceRecoveryTaskConsumerWALLockQuarantineLinkV1(absolute, info, lockStat.Nlink)
	if err != nil {
		return "", err
	}
	if quarantinePath != "" && journal.QuarantineName != "" && journal.QuarantineName != filepath.Base(quarantinePath) {
		return resultPath(quarantinePath), fmt.Errorf("existing quarantine link does not match recovery journal")
	}
	if quarantinePath == "" {
		if journal.QuarantineName != "" {
			recordedPath := filepath.Join(directory, journal.QuarantineName)
			recordedInfo, statErr := os.Lstat(recordedPath)
			if statErr == nil && !os.SameFile(info, recordedInfo) {
				return "", fmt.Errorf("recorded quarantine name is occupied by a different inode")
			}
			if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
				return "", fmt.Errorf("inspect recorded quarantine name: %w", statErr)
			}
		}
		quarantinePath, err = createResourceRecoveryTaskConsumerWALLockQuarantineLinkV1(absolute, info)
		if err != nil {
			return resultPath(quarantinePath), err
		}
		if hooks.AfterQuarantineLink != nil {
			if err := hooks.AfterQuarantineLink(quarantinePath); err != nil {
				return resultPath(quarantinePath), fmt.Errorf("after quarantine link hook: %w", err)
			}
		}
	}
	journal.Phase = "quarantined"
	journal.QuarantineName = filepath.Base(quarantinePath)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		return resultPath(quarantinePath), fmt.Errorf("persist WAL quarantine phase: %w", err)
	}
	if err := syncDirectory(directory); err != nil {
		return resultPath(quarantinePath), fmt.Errorf("sync WAL quarantine link; original lock retained: %w", err)
	}
	current, err = os.Lstat(absolute)
	if err != nil || !os.SameFile(info, current) {
		if err != nil {
			return resultPath(quarantinePath), fmt.Errorf("verify original WAL lock before unlink: %w", err)
		}
		return resultPath(quarantinePath), fmt.Errorf("original WAL lock changed after quarantine link; both names retained")
	}
	if err := os.Remove(absolute); err != nil {
		return resultPath(quarantinePath), fmt.Errorf("remove original WAL lock after quarantine: %w", err)
	}
	if hooks.AfterOriginalUnlink != nil {
		if err := hooks.AfterOriginalUnlink(quarantinePath); err != nil {
			return resultPath(quarantinePath), fmt.Errorf("after original WAL lock unlink hook: %w", err)
		}
	}
	journal.Phase = "original-removed"
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		return resultPath(quarantinePath), fmt.Errorf("persist original-lock removal phase: %w", err)
	}
	if err := syncDirectory(directory); err != nil {
		return resultPath(quarantinePath), fmt.Errorf("sync WAL directory after quarantine: %w", err)
	}
	journal.Phase = "complete"
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		return resultPath(quarantinePath), fmt.Errorf("persist completed WAL recovery journal: %w", err)
	}
	if err := validateOriginalDirectoryPath(); err != nil {
		return resultPath(quarantinePath), err
	}
	return resultPath(quarantinePath), nil
}

func sameResourceRecoveryTaskConsumerWALLockOwnerReportV1(
	a, b ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
) bool {
	return a.State == b.State &&
		a.PID == b.PID &&
		a.RecordedStartTicks == b.RecordedStartTicks &&
		a.RecordedBootID == b.RecordedBootID &&
		a.ObservedStartTicks == b.ObservedStartTicks &&
		a.ObservedBootID == b.ObservedBootID &&
		a.MetadataSHA256 == b.MetadataSHA256
}

func createResourceRecoveryTaskConsumerWALLockQuarantineLinkV1(path string, expected os.FileInfo) (string, error) {
	var random [16]byte
	for attempt := 0; attempt < 8; attempt++ {
		if _, err := rand.Read(random[:]); err != nil {
			return "", fmt.Errorf("generate WAL quarantine suffix: %w", err)
		}
		target := path + ".quarantine." + hex.EncodeToString(random[:])
		current, statErr := os.Lstat(path)
		if statErr != nil {
			return "", fmt.Errorf("revalidate WAL lock before quarantine link: %w", statErr)
		}
		if !os.SameFile(expected, current) {
			return "", fmt.Errorf("WAL lock path changed before quarantine link")
		}
		if err := os.Link(path, target); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", fmt.Errorf("create WAL quarantine hard link: %w", err)
		}
		quarantined, err := os.Lstat(target)
		if err != nil || !os.SameFile(expected, quarantined) {
			if err != nil {
				return target, fmt.Errorf("verify WAL quarantine inode: %w", err)
			}
			return target, fmt.Errorf("WAL quarantine link does not reference the pinned inode")
		}
		return target, nil
	}
	return "", fmt.Errorf("unable to allocate unique WAL quarantine name")
}

func resourceRecoveryTaskConsumerWALLockMetadataDigestV1(raw []byte) string {
	// Keep the digest algorithm identical to the read-only inspection report.
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func findResourceRecoveryTaskConsumerWALLockQuarantineLinkV1(path string, pinned os.FileInfo, linkCount uint64) (string, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("list WAL quarantine directory: %w", err)
	}
	prefix := filepath.Base(path) + ".quarantine."
	var found []string
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		candidate := filepath.Join(filepath.Dir(path), entry.Name())
		info, err := os.Lstat(candidate)
		if err != nil {
			return "", fmt.Errorf("inspect existing WAL quarantine %q: %w", candidate, err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if os.SameFile(pinned, info) {
			found = append(found, candidate)
		}
	}
	if uint64(len(found))+1 != linkCount {
		return "", fmt.Errorf("WAL lock link count does not match its original and quarantine names")
	}
	if len(found) == 0 {
		return "", nil
	}
	if len(found) != 1 {
		return "", fmt.Errorf("multiple quarantine names reference the same WAL lock inode")
	}
	return found[0], nil
}

func resumeResourceRecoveryTaskConsumerWALLockQuarantineV1(
	originalPath string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
	readIdentity resourceRecoveryTaskConsumerWALProcessIdentityReaderV1,
	syncDirectory func(string) error,
) (string, error) {
	return resumeResourceRecoveryTaskConsumerWALLockQuarantineWithHookV1(originalPath, expected, readIdentity, syncDirectory, nil)
}

// The hook is a deterministic test seam for pathname substitution at the
// final validation boundary. Production recovery always supplies nil.
func resumeResourceRecoveryTaskConsumerWALLockQuarantineWithHookV1(
	originalPath string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
	readIdentity resourceRecoveryTaskConsumerWALProcessIdentityReaderV1,
	syncDirectory func(string) error,
	beforeDirectorySync func(string) error,
) (string, error) {
	directory := filepath.Dir(originalPath)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", fmt.Errorf("list WAL quarantine directory for recovery resume: %w", err)
	}
	prefix := filepath.Base(originalPath) + ".quarantine."
	var matched string
	var matchedInfo os.FileInfo
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		suffix := strings.TrimPrefix(entry.Name(), prefix)
		if len(suffix) != 32 {
			continue
		}
		if _, decodeErr := hex.DecodeString(suffix); decodeErr != nil {
			continue
		}
		candidate := filepath.Join(directory, entry.Name())
		fd, openErr := syscall.Open(candidate, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if openErr != nil {
			if errors.Is(openErr, syscall.ELOOP) || errors.Is(openErr, os.ErrNotExist) {
				continue
			}
			return "", fmt.Errorf("open quarantine evidence %q without following symlinks: %w", candidate, openErr)
		}
		file := os.NewFile(uintptr(fd), candidate)
		info, statErr := file.Stat()
		if statErr != nil {
			_ = file.Close()
			return "", fmt.Errorf("stat quarantine evidence %q: %w", candidate, statErr)
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 ||
			stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
			_ = file.Close()
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(file, 4097))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil || len(raw) > 4096 ||
			resourceRecoveryTaskConsumerWALLockMetadataDigestV1(raw) != expected.MetadataSHA256 {
			continue
		}
		report, inspectErr := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(candidate, readIdentity)
		if inspectErr != nil || !sameResourceRecoveryTaskConsumerWALLockOwnerReportV1(report, expected) {
			continue
		}
		current, statErr := os.Lstat(candidate)
		if statErr != nil || !os.SameFile(info, current) {
			continue
		}
		switch report.State {
		case ResourceRecoveryTaskConsumerWALLockOwnerExitedV1, ResourceRecoveryTaskConsumerWALLockOwnerPIDReusedV1, ResourceRecoveryTaskConsumerWALLockOwnerBootMismatchV1:
		default:
			continue
		}
		if matched != "" {
			return "", fmt.Errorf("multiple independent quarantine files match the missing WAL lock recovery evidence")
		}
		matched = candidate
		matchedInfo = info
	}
	if matched == "" {
		return "", fmt.Errorf("original WAL lock is absent and no matching quarantine evidence was found")
	}
	// Recheck the chosen pathname and inode immediately before syncing and
	// accepting it as the sole recovery evidence.
	current, err := os.Lstat(matched)
	if err != nil || !os.SameFile(matchedInfo, current) {
		if err != nil {
			return "", fmt.Errorf("revalidate resumed WAL quarantine evidence: %w", err)
		}
		return "", fmt.Errorf("resumed WAL quarantine pathname changed during validation")
	}
	if beforeDirectorySync != nil {
		if err := beforeDirectorySync(matched); err != nil {
			return matched, fmt.Errorf("before resumed quarantine directory sync hook: %w", err)
		}
	}
	if err := syncDirectory(directory); err != nil {
		return matched, fmt.Errorf("sync resumed WAL quarantine evidence: %w", err)
	}
	// Directory sync does not pin a pathname. Revalidate after the sync so a
	// concurrent rename or replacement cannot be accepted as recovered evidence.
	current, err = os.Lstat(matched)
	if err != nil || !os.SameFile(matchedInfo, current) {
		if err != nil {
			return matched, fmt.Errorf("revalidate resumed WAL quarantine after directory sync: %w", err)
		}
		return matched, fmt.Errorf("resumed WAL quarantine pathname changed during directory sync")
	}
	return matched, nil
}
