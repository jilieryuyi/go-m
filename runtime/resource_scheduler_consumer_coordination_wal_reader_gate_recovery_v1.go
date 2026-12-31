package runtime

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RecoverFileResourceRecoveryTaskConsumerWALReaderGateV1 removes a gate only
// when its recorded process instance is proven stale. Legacy PID-only and
// unverifiable lock records are deliberately retained.
func RecoverFileResourceRecoveryTaskConsumerWALReaderGateV1(directory string) (bool, error) {
	return recoverFileResourceRecoveryTaskConsumerWALReaderGateWithSyncV1(directory, syncResourceRecoveryTaskConsumerWALDirectoryV1)
}

func recoverFileResourceRecoveryTaskConsumerWALReaderGateWithSyncV1(directory string, syncDirectory func(string) error) (recovered bool, retErr error) {
	if syncDirectory == nil {
		return false, fmt.Errorf("nil WAL reader gate directory sync function")
	}
	if directory == "" {
		return false, fmt.Errorf("empty WAL reader gate recovery directory")
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return false, fmt.Errorf("resolve WAL reader gate recovery directory: %w", err)
	}
	if err := os.MkdirAll(absolute, 0700); err != nil {
		return false, fmt.Errorf("create WAL reader gate recovery directory: %w", err)
	}

	// Use a kernel-managed advisory lock: unlike O_EXCL, flock ownership is
	// released automatically if the recovering process crashes.
	releaseGuard, err := acquireResourceRecoveryTaskConsumerWALGateRecoveryGuardV1(absolute)
	if err != nil {
		return false, fmt.Errorf("acquire WAL reader gate recovery guard: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, releaseGuard()) }()

	gatePath := filepath.Join(absolute, resourceRecoveryTaskConsumerWALReaderGateV1)
	info, err := os.Lstat(gatePath)
	if errors.Is(err, os.ErrNotExist) {
		// A prior recovery may have unlinked the gate but failed its directory
		// sync. Repeating the barrier makes that operation crash-durable.
		if syncErr := syncDirectory(absolute); syncErr != nil {
			return false, fmt.Errorf("sync WAL reader gate directory after recovery retry: %w", syncErr)
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect WAL reader gate: %w", err)
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("WAL reader gate is not a regular file")
	}

	file, err := os.Open(gatePath)
	if err != nil {
		return false, fmt.Errorf("open WAL reader gate: %w", err)
	}
	opened, statErr := file.Stat()
	if statErr != nil || !os.SameFile(info, opened) {
		closeErr := file.Close()
		if statErr != nil {
			return false, errors.Join(fmt.Errorf("stat opened WAL reader gate: %w", statErr), closeErr)
		}
		return false, errors.Join(fmt.Errorf("WAL reader gate changed while opening"), closeErr)
	}
	raw, readErr := io.ReadAll(io.LimitReader(file, 4097))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		return false, fmt.Errorf("read WAL reader gate metadata: %w", errors.Join(readErr, closeErr))
	}
	if len(raw) > 4096 {
		return false, fmt.Errorf("WAL reader gate metadata exceeds 4096 bytes")
	}

	pid, ticks, bootID, parseErr := parseResourceRecoveryTaskConsumerWALGateIdentityV1(raw)
	if parseErr != nil {
		// Old PID-only lock records cannot prove process-instance ownership.
		return false, nil
	}
	status := classifyResourceRecoveryTaskConsumerWALProcessIdentityV1(pid, ticks, bootID)
	switch status {
	case resourceRecoveryTaskConsumerWALProcessStatusExitedV1,
		resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1,
		resourceRecoveryTaskConsumerWALProcessStatusBootChangedV1:
		// Safe candidate: revalidate the same inode immediately before unlink.
	default:
		return false, nil
	}

	current, err := os.Lstat(gatePath)
	if errors.Is(err, os.ErrNotExist) {
		// Another recovery may have removed the gate after our first stat.
		// Complete the durability barrier before treating it as recovered.
		if syncErr := syncDirectory(absolute); syncErr != nil {
			return false, fmt.Errorf("sync WAL reader gate directory after concurrent recovery: %w", syncErr)
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("revalidate WAL reader gate before recovery: %w", err)
	}
	if !os.SameFile(info, current) {
		return false, nil
	}
	if err := os.Remove(gatePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if syncErr := syncDirectory(absolute); syncErr != nil {
				return false, fmt.Errorf("sync WAL reader gate directory after concurrent recovery: %w", syncErr)
			}
			return false, nil
		}
		return false, fmt.Errorf("remove stale WAL reader gate: %w", err)
	}
	if err := syncDirectory(absolute); err != nil {
		return true, fmt.Errorf("sync WAL reader gate directory after recovery: %w", err)
	}
	return true, nil
}

func parseResourceRecoveryTaskConsumerWALGateIdentityV1(raw []byte) (int, uint64, string, error) {
	fields := make(map[string]string, 3)
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || value == "" {
			return 0, 0, "", fmt.Errorf("malformed WAL reader gate metadata")
		}
		if _, exists := fields[key]; exists {
			return 0, 0, "", fmt.Errorf("duplicate WAL reader gate metadata field %q", key)
		}
		fields[key] = value
	}
	if len(fields) != 3 || fields["pid"] == "" || fields["process_start_ticks"] == "" || fields["process_boot_id"] == "" {
		return 0, 0, "", fmt.Errorf("incomplete WAL reader gate process identity")
	}
	pid, err := strconv.Atoi(fields["pid"])
	if err != nil || pid <= 0 {
		return 0, 0, "", fmt.Errorf("invalid WAL reader gate pid")
	}
	ticks, err := strconv.ParseUint(fields["process_start_ticks"], 10, 64)
	if err != nil || ticks == 0 {
		return 0, 0, "", fmt.Errorf("invalid WAL reader gate process start ticks")
	}
	bootID := fields["process_boot_id"]
	if !validResourceRecoveryTaskConsumerWALBootIDV1(bootID) {
		return 0, 0, "", fmt.Errorf("invalid WAL reader gate boot id")
	}
	return pid, ticks, bootID, nil
}
