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
	"syscall"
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
	return recoverFileResourceRecoveryTaskConsumerWALLockWithReaderAndSyncV1(path, expected, readIdentity, syncResourceRecoveryTaskConsumerWALDirectoryV1)
}

func recoverFileResourceRecoveryTaskConsumerWALLockWithReaderAndSyncV1(
	path string,
	expected ResourceRecoveryTaskConsumerWALLockOwnerReportV1,
	readIdentity resourceRecoveryTaskConsumerWALProcessIdentityReaderV1,
	syncDirectory func(string) error,
) (quarantinePath string, retErr error) {
	if path == "" { return "", fmt.Errorf("WAL lock path must not be empty") }
	if readIdentity == nil { return "", fmt.Errorf("WAL process identity reader must not be nil") }
	if syncDirectory == nil { return "", fmt.Errorf("WAL recovery directory sync function must not be nil") }
	if expected.PID <= 0 || expected.RecordedStartTicks == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(expected.RecordedBootID) || expected.MetadataSHA256 == "" {
		return "", fmt.Errorf("expected WAL lock report is incomplete; obtain it from InspectResourceRecoveryTaskConsumerWALLockOwnerV1")
	}
	absolute, err := filepath.Abs(path)
	if err != nil { return "", fmt.Errorf("resolve WAL lock path: %w", err) }
	directory := filepath.Dir(absolute)
	releaseGate, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(directory)
	if err != nil { return "", fmt.Errorf("acquire WAL writer lifecycle gate for recovery: %w", err) }
	defer func() { retErr = errors.Join(retErr, releaseGate()) }()

	first, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(absolute, readIdentity)
	if err != nil { return "", fmt.Errorf("reinspect WAL lock under lifecycle gate: %w", err) }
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
	if err != nil { return "", fmt.Errorf("open pinned WAL lock for recovery: %w", err) }
	file := os.NewFile(uintptr(fd), absolute)
	defer func() { retErr = errors.Join(retErr, file.Close()) }()
	info, err := file.Stat()
	if err != nil { return "", fmt.Errorf("stat pinned WAL lock: %w", err) }
	if !info.Mode().IsRegular() { return "", fmt.Errorf("WAL lock is not a regular file") }
	lockStat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || lockStat.Uid != uint32(os.Geteuid()) || lockStat.Nlink != 1 {
		return "", fmt.Errorf("WAL lock must be owned by the effective user and have exactly one link")
	}
	if info.Mode().Perm() != 0600 { return "", fmt.Errorf("WAL lock permissions must be 0600") }
	current, err := os.Lstat(absolute)
	if err != nil || !os.SameFile(info, current) {
		if err != nil { return "", fmt.Errorf("verify WAL lock path before recovery: %w", err) }
		return "", fmt.Errorf("WAL lock path changed while pinning")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil { return "", fmt.Errorf("read pinned WAL lock metadata: %w", err) }
	if len(raw) > 4096 { return "", fmt.Errorf("WAL lock metadata exceeds 4 KiB") }
	pinnedDigest := resourceRecoveryTaskConsumerWALLockMetadataDigestV1(raw)
	if pinnedDigest != expected.MetadataSHA256 { return "", fmt.Errorf("pinned WAL lock metadata differs from inspected metadata") }

	second, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(absolute, readIdentity)
	if err != nil { return "", fmt.Errorf("revalidate WAL lock owner before quarantine: %w", err) }
	if !sameResourceRecoveryTaskConsumerWALLockOwnerReportV1(second, expected) {
		return "", fmt.Errorf("WAL lock owner changed during recovery validation")
	}
	current, err = os.Lstat(absolute)
	if err != nil || !os.SameFile(info, current) {
		if err != nil { return "", fmt.Errorf("revalidate WAL lock inode before quarantine: %w", err) }
		return "", fmt.Errorf("WAL lock inode changed before quarantine")
	}

	quarantinePath, err = createResourceRecoveryTaskConsumerWALLockQuarantineLinkV1(absolute, info)
	if err != nil { return quarantinePath, err }
	if err := syncDirectory(directory); err != nil {
		return quarantinePath, fmt.Errorf("sync WAL quarantine link; original lock retained: %w", err)
	}
	current, err = os.Lstat(absolute)
	if err != nil || !os.SameFile(info, current) {
		if err != nil { return quarantinePath, fmt.Errorf("verify original WAL lock before unlink: %w", err) }
		return quarantinePath, fmt.Errorf("original WAL lock changed after quarantine link; both names retained")
	}
	if err := os.Remove(absolute); err != nil {
		return quarantinePath, fmt.Errorf("remove original WAL lock after quarantine: %w", err)
	}
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(directory); err != nil {
		return quarantinePath, fmt.Errorf("sync WAL directory after quarantine: %w", err)
	}
	return quarantinePath, nil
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
		if _, err := rand.Read(random[:]); err != nil { return "", fmt.Errorf("generate WAL quarantine suffix: %w", err) }
		target := path + ".quarantine." + hex.EncodeToString(random[:])
		current, statErr := os.Lstat(path)
		if statErr != nil { return "", fmt.Errorf("revalidate WAL lock before quarantine link: %w", statErr) }
		if !os.SameFile(expected, current) { return "", fmt.Errorf("WAL lock path changed before quarantine link") }
		if err := os.Link(path, target); err != nil {
			if errors.Is(err, os.ErrExist) { continue }
			return "", fmt.Errorf("create WAL quarantine hard link: %w", err)
		}
		quarantined, err := os.Lstat(target)
		if err != nil || !os.SameFile(expected, quarantined) {
			if err != nil { return target, fmt.Errorf("verify WAL quarantine inode: %w", err) }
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
