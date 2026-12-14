package runtime

import (
	"errors"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// TableIncrementalTaskCompletionAuditSnapshotEnvelope is a checksummed,
// immutable persisted copy of a strict audit report.
type TableIncrementalTaskCompletionAuditSnapshotEnvelope struct {
	Version int `json:"version"`
	Report TableIncrementalTaskCompletionAuditReport `json:"report"`
	Checksum string `json:"checksum"`
}

// SaveAuditSnapshot persists an immutable audit report. Repeating the same
// report is idempotent; reusing its digest for different report bytes fails.
func (s *TableIncrementalExecutionFileStore) SaveAuditSnapshot(report TableIncrementalTaskCompletionAuditReport) error {
	if s == nil { return fmt.Errorf("execution snapshot store is nil") }
	if report.RunID == "" || report.SnapshotVersion != 1 || !validAuditSnapshotDigest(report.SnapshotDigest) || !validAuditSnapshotDigest(report.JournalDigest) || report.JournalRecordCount < 0 {
		return fmt.Errorf("audit snapshot identity is invalid")
	}
	if err := validateAuditSnapshotReport(report); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(report.RunID)
	if err != nil { return err }
	defer unlock()
	payload, err := json.Marshal(report)
	if err != nil { return fmt.Errorf("marshal audit snapshot report: %w", err) }
	sum := sha256.Sum256(payload)
	envelope := TableIncrementalTaskCompletionAuditSnapshotEnvelope{
		Version: 1, Report: cloneTaskCompletionAuditReport(report), Checksum: hex.EncodeToString(sum[:]),
	}
	data, err := json.Marshal(envelope)
	if err != nil { return fmt.Errorf("marshal audit snapshot envelope: %w", err) }
	if len(data) > maxIncrementalExecutionSnapshotSize { return fmt.Errorf("audit snapshot exceeds %d bytes", maxIncrementalExecutionSnapshotSize) }
	path := s.auditSnapshotPath(report.RunID, report.SnapshotDigest)
	if existing, readErr := os.ReadFile(path); readErr == nil {
		if !bytes.Equal(existing, data) { return fmt.Errorf("audit snapshot digest already exists with different content") }
		return nil
	} else if !errors.Is(readErr, os.ErrNotExist) { return fmt.Errorf("read existing audit snapshot: %w", readErr) }
	if err := os.MkdirAll(s.directory, 0o700); err != nil { return fmt.Errorf("create audit snapshot directory: %w", err) }
	temp, err := os.CreateTemp(s.directory, ".audit-snapshot-*.tmp")
	if err != nil { return fmt.Errorf("create audit snapshot temporary file: %w", err) }
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil { temp.Close(); return fmt.Errorf("set audit snapshot permissions: %w", err) }
	if _, err := temp.Write(data); err != nil { temp.Close(); return fmt.Errorf("write audit snapshot: %w", err) }
	if err := temp.Sync(); err != nil { temp.Close(); return fmt.Errorf("sync audit snapshot: %w", err) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close audit snapshot: %w", err) }
	if err := os.Rename(tempName, path); err != nil {
		// Another cooperating process may have published the same immutable key.
		existing, readErr := os.ReadFile(path)
		if readErr == nil && bytes.Equal(existing, data) { return nil }
		return fmt.Errorf("publish audit snapshot: %w", err)
	}
	return syncDirectory(s.directory)
}

// LoadAuditSnapshot loads and verifies one immutable audit report by digest.
func (s *TableIncrementalExecutionFileStore) LoadAuditSnapshot(runID, digest string) (TableIncrementalTaskCompletionAuditReport, error) {
	if s == nil { return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("execution snapshot store is nil") }
	if runID == "" || !validAuditSnapshotDigest(digest) { return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("audit snapshot identity is invalid") }
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil { return TableIncrementalTaskCompletionAuditReport{}, err }
	defer unlock()
	data, err := os.ReadFile(s.auditSnapshotPath(runID, digest))
	if err != nil { return TableIncrementalTaskCompletionAuditReport{}, err }
	if len(data) > maxIncrementalExecutionSnapshotSize { return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("audit snapshot exceeds %d bytes", maxIncrementalExecutionSnapshotSize) }
	var envelope TableIncrementalTaskCompletionAuditSnapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil { return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("decode audit snapshot envelope: %w", err) }
	if envelope.Version != 1 { return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("unsupported audit snapshot envelope version %d", envelope.Version) }
	payload, err := json.Marshal(envelope.Report)
	if err != nil { return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("marshal loaded audit snapshot: %w", err) }
	sum := sha256.Sum256(payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) { return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("audit snapshot checksum mismatch") }
	if envelope.Report.RunID != runID || envelope.Report.SnapshotDigest != digest || envelope.Report.SnapshotVersion != 1 {
		return TableIncrementalTaskCompletionAuditReport{}, fmt.Errorf("audit snapshot identity mismatch")
	}
	if err := validateAuditSnapshotReport(envelope.Report); err != nil { return TableIncrementalTaskCompletionAuditReport{}, err }
	return cloneTaskCompletionAuditReport(envelope.Report), nil
}

// TableIncrementalTaskCompletionAuditComparison summarizes whether a newly
// computed audit matches a previously persisted snapshot.
type TableIncrementalTaskCompletionAuditComparison struct {
	RunID string
	StoredDigest string
	CurrentDigest string
	StoredJournalDigest string
	CurrentJournalDigest string
	StoredJournalRecordCount int
	CurrentJournalRecordCount int
	Matches bool
}

// CompareAuditSnapshot verifies the stored snapshot and compares its journal
// identity with a freshly computed strict audit report.
func (s *TableIncrementalExecutionFileStore) CompareAuditSnapshot(runID, digest string, current TableIncrementalTaskCompletionAuditReport) (TableIncrementalTaskCompletionAuditComparison, error) {
	stored, err := s.LoadAuditSnapshot(runID, digest)
	if err != nil { return TableIncrementalTaskCompletionAuditComparison{}, err }
	if current.RunID != runID || current.SnapshotVersion != 1 || !validAuditSnapshotDigest(current.SnapshotDigest) || !validAuditSnapshotDigest(current.JournalDigest) {
		return TableIncrementalTaskCompletionAuditComparison{}, fmt.Errorf("current audit report identity is invalid")
	}
	if err := validateAuditSnapshotReport(current); err != nil { return TableIncrementalTaskCompletionAuditComparison{}, err }
	return TableIncrementalTaskCompletionAuditComparison{
		RunID: runID,
		StoredDigest: stored.SnapshotDigest,
		CurrentDigest: current.SnapshotDigest,
		StoredJournalDigest: stored.JournalDigest,
		CurrentJournalDigest: current.JournalDigest,
		StoredJournalRecordCount: stored.JournalRecordCount,
		CurrentJournalRecordCount: current.JournalRecordCount,
		Matches: stored.SnapshotDigest == current.SnapshotDigest &&
			stored.JournalDigest == current.JournalDigest &&
			stored.JournalRecordCount == current.JournalRecordCount,
	}, nil
}

// ListAuditSnapshots returns sorted snapshot digests for a run. It lists
// immutable identities only; callers use LoadAuditSnapshot to verify contents.
func (s *TableIncrementalExecutionFileStore) ListAuditSnapshots(runID string) ([]string, error) {
	if s == nil { return nil, fmt.Errorf("execution snapshot store is nil") }
	if runID == "" { return nil, fmt.Errorf("execution run ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil { return nil, err }
	defer unlock()
	runHash := sha256.Sum256([]byte(runID))
	prefix := hex.EncodeToString(runHash[:]) + ".audit."
	entries, err := os.ReadDir(s.directory)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { return []string{}, nil }
		return nil, fmt.Errorf("list audit snapshots: %w", err)
	}
	digests := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() { continue }
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".json") { continue }
		digest := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".json")
		if validAuditSnapshotDigest(digest) { digests = append(digests, digest) }
	}
	sort.Strings(digests)
	return digests, nil
}

func (s *TableIncrementalExecutionFileStore) auditSnapshotPath(runID, digest string) string {
	runHash := sha256.Sum256([]byte(runID))
	return filepath.Join(s.directory, hex.EncodeToString(runHash[:])+".audit."+digest+".json")
}

func validAuditSnapshotDigest(digest string) bool {
	if len(digest) != sha256.Size*2 { return false }
	decoded, err := hex.DecodeString(digest)
	return err == nil && len(decoded) == sha256.Size && digest == hex.EncodeToString(decoded)
}

func validateAuditSnapshotReport(report TableIncrementalTaskCompletionAuditReport) error {
	if report.RunID == "" || report.SnapshotVersion != 1 || !validAuditSnapshotDigest(report.SnapshotDigest) || !validAuditSnapshotDigest(report.JournalDigest) || report.JournalRecordCount < 0 || report.CommittedOperationCount < 0 || report.CommittedOperationCount > report.JournalRecordCount {
		return fmt.Errorf("audit snapshot report is invalid")
	}
	total := 0
	lastTask := ""
	for i, task := range report.Tasks {
		if task.PlanNodeID == "" || task.OperationCount <= 0 || len(task.OperationKeys) != task.OperationCount {
			return fmt.Errorf("audit snapshot task entry %d is invalid", i)
		}
		if i > 0 && task.PlanNodeID <= lastTask { return fmt.Errorf("audit snapshot tasks are not uniquely sorted") }
		lastTask = task.PlanNodeID
		lastKey := ""
		for j, key := range task.OperationKeys {
			if key == "" || (j > 0 && key <= lastKey) { return fmt.Errorf("audit snapshot operation keys are not uniquely sorted") }
			lastKey = key
		}
		total += task.OperationCount
	}
	if total != report.CommittedOperationCount { return fmt.Errorf("audit snapshot operation count mismatch") }
	return nil
}

func cloneTaskCompletionAuditReport(report TableIncrementalTaskCompletionAuditReport) TableIncrementalTaskCompletionAuditReport {
	clone := report
	if report.Tasks != nil { clone.Tasks = make([]TableIncrementalTaskCompletionAuditEntry, len(report.Tasks)) }
	for i, task := range report.Tasks {
		clone.Tasks[i] = task
		clone.Tasks[i].OperationKeys = append([]string(nil), task.OperationKeys...)
	}
	return clone
}
