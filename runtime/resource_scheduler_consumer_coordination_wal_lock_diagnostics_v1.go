package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// ResourceRecoveryTaskConsumerWALLockOwnerStateV1 is a read-only diagnosis.
// None of these states authorizes automatic lock removal.
type ResourceRecoveryTaskConsumerWALLockOwnerStateV1 string

const (
	ResourceRecoveryTaskConsumerWALLockOwnerLiveV1 ResourceRecoveryTaskConsumerWALLockOwnerStateV1 = "live"
	ResourceRecoveryTaskConsumerWALLockOwnerExitedV1 ResourceRecoveryTaskConsumerWALLockOwnerStateV1 = "exited"
	ResourceRecoveryTaskConsumerWALLockOwnerPIDReusedV1 ResourceRecoveryTaskConsumerWALLockOwnerStateV1 = "pid-reused"
	ResourceRecoveryTaskConsumerWALLockOwnerBootMismatchV1 ResourceRecoveryTaskConsumerWALLockOwnerStateV1 = "boot-mismatch"
	ResourceRecoveryTaskConsumerWALLockOwnerUnknownV1 ResourceRecoveryTaskConsumerWALLockOwnerStateV1 = "unknown"
	ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1 ResourceRecoveryTaskConsumerWALLockOwnerStateV1 = "malformed"
)

// ResourceRecoveryTaskConsumerWALLockOwnerReportV1 describes lock metadata
// without changing the lock file. Unknown is deliberately fail-closed.
type ResourceRecoveryTaskConsumerWALLockOwnerReportV1 struct {
	State ResourceRecoveryTaskConsumerWALLockOwnerStateV1
	PID int
	RecordedStartTicks uint64
	ObservedStartTicks uint64
	RecordedBootID string
	ObservedBootID string
	Detail string
	MetadataSHA256 string
}

type resourceRecoveryTaskConsumerWALProcessIdentityReaderV1 func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error)

// InspectResourceRecoveryTaskConsumerWALLockOwnerV1 classifies the owner
// recorded in a lock sidecar. It never deletes, renames, or repairs the lock.
func InspectResourceRecoveryTaskConsumerWALLockOwnerV1(path string) (ResourceRecoveryTaskConsumerWALLockOwnerReportV1, error) {
	return inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, readResourceRecoveryTaskConsumerWALProcessIdentityV1)
}

func inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(
	path string, readIdentity resourceRecoveryTaskConsumerWALProcessIdentityReaderV1,
) (ResourceRecoveryTaskConsumerWALLockOwnerReportV1, error) {
	report := ResourceRecoveryTaskConsumerWALLockOwnerReportV1{State: ResourceRecoveryTaskConsumerWALLockOwnerUnknownV1}
	if path == "" { return report, fmt.Errorf("WAL lock path must not be empty") }
	if readIdentity == nil { return report, fmt.Errorf("WAL process identity reader must not be nil") }
	info, err := os.Lstat(path)
	if err != nil { return report, fmt.Errorf("stat WAL lock: %w", err) }
	if !info.Mode().IsRegular() { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "lock path is not a regular file"; return report, nil }
	file, err := os.Open(path)
	if err != nil { return report, fmt.Errorf("open WAL lock metadata: %w", err) }
	opened, statErr := file.Stat()
	if statErr != nil { _ = file.Close(); return report, fmt.Errorf("stat opened WAL lock metadata: %w", statErr) }
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) { _ = file.Close(); return report, fmt.Errorf("WAL lock metadata changed while opening") }
	data, readErr := io.ReadAll(io.LimitReader(file, 4097))
	closeErr := file.Close()
	if readErr != nil { return report, fmt.Errorf("read WAL lock metadata: %w", readErr) }
	if len(data) > 4096 { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "lock metadata exceeds 4 KiB limit"; return report, nil }
	if closeErr != nil { return report, fmt.Errorf("close WAL lock metadata: %w", closeErr) }
	digest := sha256.Sum256(data)
	report.MetadataSHA256 = hex.EncodeToString(digest[:])
	// Lock metadata is a canonical line-oriented sidecar. Do not use
	// TrimSpace here: it silently accepts trailing spaces, tabs, and extra
	// blank lines, making distinct byte sequences equivalent on disk.
	if len(data) == 0 || data[len(data)-1] != '\n' || (len(data) > 1 && data[len(data)-2] == '\n') {
		report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1
		report.Detail = "lock metadata is not canonically newline-terminated"
		return report, nil
	}
	fields := make(map[string]string, 3)
	for _, line := range strings.Split(string(data[:len(data)-1]), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "malformed lock metadata line"; return report, nil }
		if _, exists := fields[parts[0]]; exists { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "duplicate lock metadata key"; return report, nil }
		if parts[0] != "pid" && parts[0] != "process_start_ticks" && parts[0] != "process_boot_id" { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "unknown lock metadata key"; return report, nil }
		fields[parts[0]] = parts[1]
	}
	pidText, ok := fields["pid"]
	if !ok { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "missing pid"; return report, nil }
	pid, err := strconv.Atoi(pidText)
	if err != nil || pid <= 0 { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "invalid pid"; return report, nil }
	report.PID = pid
	startText, hasStart := fields["process_start_ticks"]
	bootID, hasBoot := fields["process_boot_id"]
	if hasStart != hasBoot { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "incomplete process identity"; return report, nil }
	if !hasStart { report.Detail = "lock contains PID only; process identity is unavailable"; return report, nil }
	start, err := strconv.ParseUint(startText, 10, 64)
	if err != nil || start == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(bootID) { report.State = ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1; report.Detail = "invalid process identity metadata"; return report, nil }
	report.RecordedStartTicks, report.RecordedBootID = start, bootID
	observed, err := readIdentity(pid)
	if err != nil {
		if errors.Is(err, errResourceRecoveryTaskConsumerWALProcessNotFoundV1) { report.State = ResourceRecoveryTaskConsumerWALLockOwnerExitedV1; report.Detail = "recorded process no longer exists"; return report, nil }
		report.Detail = fmt.Sprintf("process identity could not be verified: %v", err)
		return report, nil
	}
	report.ObservedStartTicks, report.ObservedBootID = observed.StartTicks, observed.BootID
	if observed.PID != pid || observed.StartTicks == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(observed.BootID) {
		report.Detail = "observed process identity is incomplete or inconsistent"
		return report, nil
	}
	if observed.BootID != bootID { report.State = ResourceRecoveryTaskConsumerWALLockOwnerBootMismatchV1; report.Detail = "lock belongs to a different boot"; return report, nil }
	if observed.StartTicks != start { report.State = ResourceRecoveryTaskConsumerWALLockOwnerPIDReusedV1; report.Detail = "PID now identifies a different process"; return report, nil }
	if observed.State == 'Z' || observed.State == 'X' { report.State = ResourceRecoveryTaskConsumerWALLockOwnerExitedV1; report.Detail = "recorded process is a zombie or dead"; return report, nil }
	report.State = ResourceRecoveryTaskConsumerWALLockOwnerLiveV1
	report.Detail = "process identity matches lock metadata"
	return report, nil
}
