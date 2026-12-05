package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ErrTableIncrementalTaskLeaseHeld means another worker owns an unexpired lease.
var ErrTableIncrementalTaskLeaseHeld = errors.New("incremental task lease is held")

// TableIncrementalTaskLeaseRecord is the durable high-water mark for one
// (RunID, PlanNodeID). Token is never reset, including after release/expiry.
type TableIncrementalTaskLeaseRecord struct {
	RunID string `json:"runId"`
	PlanNodeID string `json:"planNodeId"`
	WorkerID string `json:"workerId,omitempty"`
	Token uint64 `json:"token"`
	ExpiresAt time.Time `json:"expiresAt,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// TableIncrementalTaskLeaseStore is the cross-executor authority for task
// ownership. Implementations must serialize Acquire/Renew/IsCurrent per task.
type TableIncrementalTaskLeaseStore interface {
	Acquire(runID, planNodeID, workerID string, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error)
	Renew(lease TableIncrementalTaskLease, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error)
	IsCurrent(lease TableIncrementalTaskLease, now time.Time) (bool, error)
}

// MemoryTableIncrementalTaskLeaseStore is a process-local reference
// implementation. Use the file implementation for cooperating processes.
type MemoryTableIncrementalTaskLeaseStore struct {
	mu sync.Mutex
	records map[string]TableIncrementalTaskLeaseRecord
}

func NewMemoryTableIncrementalTaskLeaseStore() *MemoryTableIncrementalTaskLeaseStore {
	return &MemoryTableIncrementalTaskLeaseStore{records: make(map[string]TableIncrementalTaskLeaseRecord)}
}

func (s *MemoryTableIncrementalTaskLeaseStore) Acquire(runID, planNodeID, workerID string, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error) {
	if s == nil { return TableIncrementalTaskLease{}, fmt.Errorf("task lease store is nil") }
	if err := validateTaskLeaseRequest(runID, planNodeID, workerID, duration); err != nil { return TableIncrementalTaskLease{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.records == nil { s.records = make(map[string]TableIncrementalTaskLeaseRecord) }
	key := taskLeaseKey(runID, planNodeID)
	record := s.records[key]
	if record.WorkerID != "" && record.ExpiresAt.After(now) { return TableIncrementalTaskLease{}, ErrTableIncrementalTaskLeaseHeld }
	if record.Token == ^uint64(0) { return TableIncrementalTaskLease{}, fmt.Errorf("task lease fencing token exhausted") }
	record.RunID, record.PlanNodeID = runID, planNodeID
	record.WorkerID = workerID
	record.Token++
	record.ExpiresAt = now.Add(duration)
	record.UpdatedAt = now
	s.records[key] = record
	return leaseFromRecord(record), nil
}

func (s *MemoryTableIncrementalTaskLeaseStore) Renew(lease TableIncrementalTaskLease, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error) {
	if s == nil { return TableIncrementalTaskLease{}, fmt.Errorf("task lease store is nil") }
	if duration <= 0 { return TableIncrementalTaskLease{}, fmt.Errorf("lease duration must be positive") }
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[taskLeaseKey(lease.RunID, lease.PlanNodeID)]
	if !ok || !taskLeaseRecordMatches(record, lease) { return TableIncrementalTaskLease{}, ErrTableIncrementalTaskLeaseFenced }
	if !record.ExpiresAt.After(now) { return TableIncrementalTaskLease{}, ErrTableIncrementalTaskLeaseExpired }
	record.ExpiresAt = now.Add(duration)
	record.UpdatedAt = now
	s.records[taskLeaseKey(lease.RunID, lease.PlanNodeID)] = record
	return leaseFromRecord(record), nil
}

func (s *MemoryTableIncrementalTaskLeaseStore) IsCurrent(lease TableIncrementalTaskLease, now time.Time) (bool, error) {
	if s == nil { return false, fmt.Errorf("task lease store is nil") }
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[taskLeaseKey(lease.RunID, lease.PlanNodeID)]
	return ok && taskLeaseRecordMatches(record, lease) && record.ExpiresAt.After(now), nil
}

// FileTableIncrementalTaskLeaseStore persists lease high-water marks as
// checksummed JSON records. Lock files serialize cooperating processes.
type FileTableIncrementalTaskLeaseStore struct {
	mu sync.Mutex
	directory string
}

type taskLeaseFileEnvelope struct {
	Version int `json:"version"`
	Payload json.RawMessage `json:"payload"`
	Checksum string `json:"checksum"`
}

func NewFileTableIncrementalTaskLeaseStore(directory string) (*FileTableIncrementalTaskLeaseStore, error) {
	if directory == "" { return nil, fmt.Errorf("task lease directory must not be empty") }
	return &FileTableIncrementalTaskLeaseStore{directory: filepath.Clean(directory)}, nil
}

func (s *FileTableIncrementalTaskLeaseStore) Acquire(runID, planNodeID, workerID string, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error) {
	if s == nil { return TableIncrementalTaskLease{}, fmt.Errorf("task lease store is nil") }
	if err := validateTaskLeaseRequest(runID, planNodeID, workerID, duration); err != nil { return TableIncrementalTaskLease{}, err }
	var result TableIncrementalTaskLease
	err := s.withLockedRecord(runID, planNodeID, func(record TableIncrementalTaskLeaseRecord, found bool) (TableIncrementalTaskLeaseRecord, error) {
		if found && record.WorkerID != "" && record.ExpiresAt.After(now) { return record, ErrTableIncrementalTaskLeaseHeld }
		if record.Token == ^uint64(0) { return record, fmt.Errorf("task lease fencing token exhausted") }
		record.RunID, record.PlanNodeID, record.WorkerID = runID, planNodeID, workerID
		record.Token++
		record.ExpiresAt = now.Add(duration)
		record.UpdatedAt = now
		result = leaseFromRecord(record)
		return record, nil
	})
	return result, err
}

func (s *FileTableIncrementalTaskLeaseStore) Renew(lease TableIncrementalTaskLease, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error) {
	if s == nil { return TableIncrementalTaskLease{}, fmt.Errorf("task lease store is nil") }
	if duration <= 0 { return TableIncrementalTaskLease{}, fmt.Errorf("lease duration must be positive") }
	var result TableIncrementalTaskLease
	err := s.withLockedRecord(lease.RunID, lease.PlanNodeID, func(record TableIncrementalTaskLeaseRecord, found bool) (TableIncrementalTaskLeaseRecord, error) {
		if !found || !taskLeaseRecordMatches(record, lease) { return record, ErrTableIncrementalTaskLeaseFenced }
		if !record.ExpiresAt.After(now) { return record, ErrTableIncrementalTaskLeaseExpired }
		record.ExpiresAt = now.Add(duration)
		record.UpdatedAt = now
		result = leaseFromRecord(record)
		return record, nil
	})
	return result, err
}

func (s *FileTableIncrementalTaskLeaseStore) IsCurrent(lease TableIncrementalTaskLease, now time.Time) (bool, error) {
	if s == nil { return false, fmt.Errorf("task lease store is nil") }
	var current bool
	err := s.withLockedRecord(lease.RunID, lease.PlanNodeID, func(record TableIncrementalTaskLeaseRecord, found bool) (TableIncrementalTaskLeaseRecord, error) {
		current = found && taskLeaseRecordMatches(record, lease) && record.ExpiresAt.After(now)
		return record, nil
	})
	return current, err
}

func (s *FileTableIncrementalTaskLeaseStore) withLockedRecord(runID, planNodeID string, update func(TableIncrementalTaskLeaseRecord, bool) (TableIncrementalTaskLeaseRecord, error)) error {
	if runID == "" || planNodeID == "" { return fmt.Errorf("run ID and plan node ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	base := &TableIncrementalExecutionFileStore{directory:s.directory}
	unlock, err := base.acquireRunLock(runID)
	if err != nil { return err }
	defer unlock()
	record, found, err := s.readRecord(runID, planNodeID)
	if err != nil { return err }
	next, err := update(record, found)
	if err != nil { return err }
	if !found || next != record {
		return s.writeRecord(next)
	}
	return nil
}

func (s *FileTableIncrementalTaskLeaseStore) recordPath(runID, planNodeID string) string {
	sum := sha256.Sum256([]byte(runID + "\x00" + planNodeID))
	return filepath.Join(s.directory, "task-leases", hex.EncodeToString(sum[:])+".json")
}

func (s *FileTableIncrementalTaskLeaseStore) readRecord(runID, planNodeID string) (TableIncrementalTaskLeaseRecord, bool, error) {
	data, err := os.ReadFile(s.recordPath(runID, planNodeID))
	if os.IsNotExist(err) { return TableIncrementalTaskLeaseRecord{}, false, nil }
	if err != nil { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("read task lease record: %w", err) }
	if len(data) > 64*1024 { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("task lease record exceeds size limit") }
	var envelope taskLeaseFileEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("decode task lease envelope: %w", err) }
	if envelope.Version != 1 { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("unsupported task lease record version %d", envelope.Version) }
	sum := sha256.Sum256(envelope.Payload)
	if hex.EncodeToString(sum[:]) != envelope.Checksum { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("task lease checksum mismatch") }
	var record TableIncrementalTaskLeaseRecord
	if err := json.Unmarshal(envelope.Payload, &record); err != nil { return record, false, fmt.Errorf("decode task lease payload: %w", err) }
	if record.RunID != runID || record.PlanNodeID != planNodeID || record.Token == 0 { return record, false, fmt.Errorf("task lease record identity is invalid") }
	return record, true, nil
}

func (s *FileTableIncrementalTaskLeaseStore) writeRecord(record TableIncrementalTaskLeaseRecord) error {
	payload, err := json.Marshal(record)
	if err != nil { return fmt.Errorf("marshal task lease record: %w", err) }
	sum := sha256.Sum256(payload)
	envelope, err := json.Marshal(taskLeaseFileEnvelope{Version:1, Payload:payload, Checksum:hex.EncodeToString(sum[:])})
	if err != nil { return fmt.Errorf("marshal task lease envelope: %w", err) }
	path := s.recordPath(record.RunID, record.PlanNodeID)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil { return fmt.Errorf("create task lease directory: %w", err) }
	file, err := os.CreateTemp(filepath.Dir(path), ".lease-*.tmp")
	if err != nil { return fmt.Errorf("create task lease temp file: %w", err) }
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(0600); err != nil { file.Close(); return fmt.Errorf("chmod task lease temp file: %w", err) }
	if _, err := file.Write(envelope); err != nil { file.Close(); return fmt.Errorf("write task lease temp file: %w", err) }
	if err := file.Sync(); err != nil { file.Close(); return fmt.Errorf("sync task lease temp file: %w", err) }
	if err := file.Close(); err != nil { return fmt.Errorf("close task lease temp file: %w", err) }
	if err := os.Rename(temp, path); err != nil { return fmt.Errorf("replace task lease record: %w", err) }
	dir, err := os.Open(filepath.Dir(path))
	if err != nil { return fmt.Errorf("open task lease directory: %w", err) }
	defer dir.Close()
	if err := dir.Sync(); err != nil { return fmt.Errorf("sync task lease directory: %w", err) }
	return nil
}

func validateTaskLeaseRequest(runID, planNodeID, workerID string, duration time.Duration) error {
	if runID == "" || planNodeID == "" || workerID == "" { return fmt.Errorf("run ID, plan node ID, and worker ID must not be empty") }
	if duration <= 0 { return fmt.Errorf("lease duration must be positive") }
	return nil
}

func taskLeaseKey(runID, planNodeID string) string { return runID + "\x00" + planNodeID }
func leaseFromRecord(record TableIncrementalTaskLeaseRecord) TableIncrementalTaskLease {
	return TableIncrementalTaskLease{RunID:record.RunID, PlanNodeID:record.PlanNodeID, WorkerID:record.WorkerID, Token:record.Token, ExpiresAt:record.ExpiresAt}
}
func taskLeaseRecordMatches(record TableIncrementalTaskLeaseRecord, lease TableIncrementalTaskLease) bool {
	return record.RunID == lease.RunID && record.PlanNodeID == lease.PlanNodeID &&
		record.WorkerID == lease.WorkerID && record.Token == lease.Token &&
		record.ExpiresAt.Equal(lease.ExpiresAt)
}
