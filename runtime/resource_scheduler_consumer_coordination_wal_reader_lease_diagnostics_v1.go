package runtime

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1 describes one lease
// entry without deciding whether its owner is alive or reclaiming the entry.
type ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1 struct {
	Name           string
	RegularFile    bool
	Size           int64
	ModifiedAt     time.Time
	MetadataValid  bool
	OwnerPID       int
	CreatedAt      time.Time
	MetadataIssue  string
}

// ResourceRecoveryTaskConsumerWALReaderLeaseReportV1 is a conservative,
// read-only snapshot of the reader lease directory.
type ResourceRecoveryTaskConsumerWALReaderLeaseReportV1 struct {
	Directory string
	Entries   []ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1
}

// InspectFileResourceRecoveryTaskConsumerWALReaderLeasesV1 takes the reader
// gate while enumerating lease entries. It never removes, repairs, or adopts
// an entry. A PID and timestamp are diagnostic hints, not proof of liveness.
func InspectFileResourceRecoveryTaskConsumerWALReaderLeasesV1(
	directory string,
) (report ResourceRecoveryTaskConsumerWALReaderLeaseReportV1, retErr error) {
	if directory == "" {
		return report, fmt.Errorf("empty WAL reader lease inspection directory")
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return report, fmt.Errorf("resolve WAL reader lease directory: %w", err)
	}
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(absolute)
	if err != nil {
		return report, fmt.Errorf("acquire WAL reader gate for inspection: %w", err)
	}
	defer func() {
		if releaseErr := gate.Release(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL reader gate after inspection: %w", releaseErr))
		}
	}()
	entries, err := os.ReadDir(filepath.Join(absolute, resourceRecoveryTaskConsumerWALReaderDirectoryV1))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return report, fmt.Errorf("read WAL reader lease directory: %w", err)
	}
	report.Directory = absolute
	for _, entry := range entries {
		diagnostic := ResourceRecoveryTaskConsumerWALReaderLeaseDiagnosticV1{
			Name: entry.Name(),
		}
		path := filepath.Join(absolute, resourceRecoveryTaskConsumerWALReaderDirectoryV1, entry.Name())
		info, statErr := os.Lstat(path)
		if statErr != nil {
			diagnostic.MetadataIssue = fmt.Sprintf("lstat lease entry: %v", statErr)
			report.Entries = append(report.Entries, diagnostic)
			continue
		}
		diagnostic.RegularFile = info.Mode().IsRegular()
		diagnostic.Size = info.Size()
		diagnostic.ModifiedAt = info.ModTime()
		if !diagnostic.RegularFile {
			diagnostic.MetadataIssue = "lease entry is not a regular file"
			report.Entries = append(report.Entries, diagnostic)
			continue
		}
		file, openErr := os.Open(path)
		if openErr != nil {
			diagnostic.MetadataIssue = fmt.Sprintf("open lease metadata: %v", openErr)
			report.Entries = append(report.Entries, diagnostic)
			continue
		}
		openedInfo, openedStatErr := file.Stat()
		if openedStatErr != nil || !os.SameFile(info, openedInfo) {
			if openedStatErr != nil {
				diagnostic.MetadataIssue = fmt.Sprintf("stat opened lease: %v", openedStatErr)
			} else {
				diagnostic.MetadataIssue = "lease entry changed while being inspected"
			}
			_ = file.Close()
			report.Entries = append(report.Entries, diagnostic)
			continue
		}
		metadata, readErr := io.ReadAll(io.LimitReader(file, 4097))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil {
			diagnostic.MetadataIssue = fmt.Sprintf("read lease metadata: %v", errors.Join(readErr, closeErr))
			report.Entries = append(report.Entries, diagnostic)
			continue
		}
		if len(metadata) > 4096 {
			diagnostic.MetadataIssue = "lease metadata exceeds 4096 bytes"
			report.Entries = append(report.Entries, diagnostic)
			continue
		}
		pid, createdAt, startTicks, parseErr := parseResourceRecoveryTaskConsumerWALReaderLeaseMetadataV1(metadata)
		if parseErr != nil {
			diagnostic.MetadataIssue = parseErr.Error()
		} else {
			diagnostic.MetadataValid = true
			diagnostic.OwnerPID = pid
			diagnostic.CreatedAt = createdAt
		}
		report.Entries = append(report.Entries, diagnostic)
	}
	return report, nil
}

func parseResourceRecoveryTaskConsumerWALReaderLeaseMetadataV1(
	metadata []byte,
) (int, time.Time, uint64, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(metadata)))
	scanner.Buffer(make([]byte, 256), 4096)
	var pidText, createdAtText, startTicksText string
	lineCount := 0
	for scanner.Scan() {
		lineCount++
		line := scanner.Text()
		key, value, ok := strings.Cut(line, "=")
		if !ok || value == "" {
			return 0, time.Time{}, 0, fmt.Errorf("malformed reader lease metadata line %d", lineCount)
		}
		switch key {
		case "pid":
			if pidText != "" {
				return 0, time.Time{}, fmt.Errorf("duplicate reader lease pid field")
			}
			pidText = value
		case "process_start_ticks":\n\t\t\tif startTicksText != "" { return 0, time.Time{}, 0, fmt.Errorf("duplicate reader lease process_start_ticks field") }\n\t\t\tstartTicksText = value\n\t\tcase "created_at":
			if createdAtText != "" {
				return 0, time.Time{}, fmt.Errorf("duplicate reader lease created_at field")
			}
			createdAtText = value
		default:
			return 0, time.Time{}, fmt.Errorf("unknown reader lease metadata field %q", key)
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, time.Time{}, fmt.Errorf("scan reader lease metadata: %w", err)
	}
	if (lineCount != 2 && lineCount != 3) || pidText == "" || createdAtText == "" || (lineCount == 3 && startTicksText == "") {
		return 0, time.Time{}, fmt.Errorf("reader lease metadata must contain exactly pid and created_at")
	}
	pid, err := strconv.Atoi(pidText)
	if err != nil || pid <= 0 {
		return 0, time.Time{}, fmt.Errorf("invalid reader lease pid %q", pidText)
	}
	createdAt, err := time.Parse(time.RFC3339Nano, createdAtText)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("invalid reader lease created_at %q", createdAtText)
	}
	var startTicks uint64\n\tif startTicksText != "" {\n\t\tstartTicks, err = strconv.ParseUint(startTicksText, 10, 64)\n\t\tif err != nil || startTicks == 0 { return 0, time.Time{}, 0, fmt.Errorf("invalid reader lease process_start_ticks %q", startTicksText) }\n\t}\n\treturn pid, createdAt, startTicks, nil
}
