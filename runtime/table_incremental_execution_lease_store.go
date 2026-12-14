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

// TableIncrementalTaskIdempotencyKey returns a stable key for one logical
// task operation. Worker identity, attempt, and fencing token are deliberately
// excluded so retries target the same downstream idempotency slot.
func TableIncrementalTaskIdempotencyKey(runID, planNodeID, operationIdentity string) (string, error) {
	if runID == "" || planNodeID == "" || operationIdentity == "" {
		return "", fmt.Errorf("run ID, plan node ID, and operation identity must not be empty")
	}
	sum := sha256.Sum256([]byte(runID + "\x00" + planNodeID + "\x00" + operationIdentity))
	return hex.EncodeToString(sum[:]), nil
}

// ErrTableIncrementalTaskLeaseHeld means another worker owns an unexpired lease.
var ErrTableIncrementalTaskLeaseHeld = errors.New("incremental task lease is held")

// ErrTableIncrementalTaskLeaseCompleted means the task has been finalized and cannot be claimed again.
var ErrTableIncrementalTaskLeaseCompleted = errors.New("incremental task lease already completed")

// TableIncrementalTaskLeaseRecord is the durable high-water mark for one
// (RunID, PlanNodeID). Token is never reset, including after release/expiry.
type TableIncrementalTaskLeaseRecord struct {
	RunID string `json:"runId"`
	PlanNodeID string `json:"planNodeId"`
	WorkerID string `json:"workerId,omitempty"`
	Token uint64 `json:"token"`
	ExpiresAt time.Time `json:"expiresAt,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
	Completed bool `json:"completed,omitempty"`
	CompletedWorkerID string `json:"completedWorkerId,omitempty"`
	CompletedLeaseExpiresAt time.Time `json:"completedLeaseExpiresAt,omitempty"`
}

// TableIncrementalTaskLeaseStore is the cross-executor authority for task
// ownership. Implementations must serialize Acquire/Renew/IsCurrent/Complete per task.
type TableIncrementalTaskLeaseStore interface {
	Acquire(runID, planNodeID, workerID string, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error)
	Renew(lease TableIncrementalTaskLease, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error)
	IsCurrent(lease TableIncrementalTaskLease, now time.Time) (bool, error)
	Complete(lease TableIncrementalTaskLease, now time.Time) error
}

// TableIncrementalTaskLeaseRecordReader is an optional read capability for
// recovery and diagnostics. It is deliberately separate from
// TableIncrementalTaskLeaseStore so existing custom stores remain compatible.
type TableIncrementalTaskLeaseRecordReader interface {
	Lookup(runID, planNodeID string) (TableIncrementalTaskLeaseRecord, bool, error)
}

// TableIncrementalTaskLeaseCommitGuard holds the shared ownership lock while
// the caller publishes an already committed result. Acquire/Renew/Complete
// cannot cross the callback boundary for this task.
type TableIncrementalTaskLeaseCommitGuard interface {
	WithCurrentIdentity(runID, planNodeID, workerID string, token uint64, now time.Time, allowCompleted bool, publish func() error) error
}

// TableIncrementalTaskLeaseRecordState is the state of a durable lease record
// at a caller-supplied instant. A missing record is represented by found=false
// from Lookup, not by a synthetic state.
type TableIncrementalTaskLeaseRecordState string

const (
	TableIncrementalTaskLeaseRecordUnclaimed TableIncrementalTaskLeaseRecordState = "unclaimed"
	TableIncrementalTaskLeaseRecordActive TableIncrementalTaskLeaseRecordState = "active"
	TableIncrementalTaskLeaseRecordExpired TableIncrementalTaskLeaseRecordState = "expired"
	TableIncrementalTaskLeaseRecordCompleted TableIncrementalTaskLeaseRecordState = "completed"
)

// StateAt classifies a lease record without consulting wall-clock time.
func (record TableIncrementalTaskLeaseRecord) StateAt(now time.Time) TableIncrementalTaskLeaseRecordState {
	if record.Completed { return TableIncrementalTaskLeaseRecordCompleted }
	if record.Token == 0 { return TableIncrementalTaskLeaseRecordUnclaimed }
	if record.WorkerID != "" && record.ExpiresAt.After(now) { return TableIncrementalTaskLeaseRecordActive }
	return TableIncrementalTaskLeaseRecordExpired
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

// Lookup returns a detached value copy of the current durable lease record.
func (s *MemoryTableIncrementalTaskLeaseStore) Lookup(runID, planNodeID string) (TableIncrementalTaskLeaseRecord, bool, error) {
	if s == nil { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("task lease store is nil") }
	if runID == "" || planNodeID == "" { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("run ID and plan node ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[taskLeaseKey(runID, planNodeID)]
	return record, ok, nil
}

func (s *MemoryTableIncrementalTaskLeaseStore) Acquire(runID, planNodeID, workerID string, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error) {
	if s == nil { return TableIncrementalTaskLease{}, fmt.Errorf("task lease store is nil") }
	if err := validateTaskLeaseRequest(runID, planNodeID, workerID, duration); err != nil { return TableIncrementalTaskLease{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.records == nil { s.records = make(map[string]TableIncrementalTaskLeaseRecord) }
	key := taskLeaseKey(runID, planNodeID)
	record := s.records[key]
	if record.Completed { return TableIncrementalTaskLease{}, ErrTableIncrementalTaskLeaseCompleted }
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
	return ok && !record.Completed && taskLeaseRecordMatches(record, lease) && record.ExpiresAt.After(now), nil
}

// WithCurrentIdentity serializes publication against lease ownership changes.
func (s *MemoryTableIncrementalTaskLeaseStore) WithCurrentIdentity(runID, planNodeID, workerID string, token uint64, now time.Time, allowCompleted bool, publish func() error) error {
	if s == nil { return fmt.Errorf("task lease store is nil") }
	if runID == "" || planNodeID == "" || workerID == "" || token == 0 || publish == nil {
		return fmt.Errorf("lease identity and publish callback are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[taskLeaseKey(runID, planNodeID)]
	if !ok || record.RunID != runID || record.PlanNodeID != planNodeID || record.Token != token {
		return ErrTableIncrementalTaskLeaseFenced
	}
	if record.Completed {
		if !allowCompleted || record.CompletedWorkerID != workerID {
			return ErrTableIncrementalTaskLeaseFenced
		}
	} else if record.WorkerID != workerID || !record.ExpiresAt.After(now) {
		return ErrTableIncrementalTaskLeaseFenced
	}
	return publish()
}

// Complete atomically finalizes a lease so a later Acquire cannot resurrect a task.
func (s *MemoryTableIncrementalTaskLeaseStore) Complete(lease TableIncrementalTaskLease, now time.Time) error {
	if s == nil { return fmt.Errorf("task lease store is nil") }
	s.mu.Lock()
	defer s.mu.Unlock()
	key := taskLeaseKey(lease.RunID, lease.PlanNodeID)
	record, ok := s.records[key]
	if !ok { return ErrTableIncrementalTaskLeaseFenced }
	if record.Completed {
		if taskLeaseCompletedRecordMatches(record, lease) { return nil }
		return ErrTableIncrementalTaskLeaseFenced
	}
	if !taskLeaseRecordMatches(record, lease) { return ErrTableIncrementalTaskLeaseFenced }
	if !record.ExpiresAt.After(now) { return ErrTableIncrementalTaskLeaseExpired }
	record.CompletedWorkerID = lease.WorkerID
	record.CompletedLeaseExpiresAt = lease.ExpiresAt
	record.WorkerID = ""
	record.ExpiresAt = time.Time{}
	record.Completed = true
	record.UpdatedAt = now
	s.records[key] = record
	return nil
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

// Lookup reads a lease record under the same cross-process lock used by
// Acquire, Renew, and Complete, so callers never observe a torn transition.
func (s *FileTableIncrementalTaskLeaseStore) Lookup(runID, planNodeID string) (TableIncrementalTaskLeaseRecord, bool, error) {
	if s == nil { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("task lease store is nil") }
	if runID == "" || planNodeID == "" { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("run ID and plan node ID must not be empty") }
	var result TableIncrementalTaskLeaseRecord
	var found bool
	err := s.withLockedRecord(runID, planNodeID, func(record TableIncrementalTaskLeaseRecord, exists bool) (TableIncrementalTaskLeaseRecord, error) {
		result, found = record, exists
		return record, nil
	})
	return result, found, err
}

func (s *FileTableIncrementalTaskLeaseStore) Acquire(runID, planNodeID, workerID string, now time.Time, duration time.Duration) (TableIncrementalTaskLease, error) {
	if s == nil { return TableIncrementalTaskLease{}, fmt.Errorf("task lease store is nil") }
	if err := validateTaskLeaseRequest(runID, planNodeID, workerID, duration); err != nil { return TableIncrementalTaskLease{}, err }
	var result TableIncrementalTaskLease
	err := s.withLockedRecord(runID, planNodeID, func(record TableIncrementalTaskLeaseRecord, found bool) (TableIncrementalTaskLeaseRecord, error) {
		if found && record.Completed { return record, ErrTableIncrementalTaskLeaseCompleted }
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
		current = found && !record.Completed && taskLeaseRecordMatches(record, lease) && record.ExpiresAt.After(now)
		return record, nil
	})
	return current, err
}

// WithCurrentIdentity holds the cross-process lease lock until publication
// finishes, preventing Acquire/Renew/Complete from crossing the commit.
func (s *FileTableIncrementalTaskLeaseStore) WithCurrentIdentity(runID, planNodeID, workerID string, token uint64, now time.Time, allowCompleted bool, publish func() error) error {
	if s == nil { return fmt.Errorf("task lease store is nil") }
	if runID == "" || planNodeID == "" || workerID == "" || token == 0 || publish == nil {
		return fmt.Errorf("lease identity and publish callback are required")
	}
	return s.withLockedRecord(runID, planNodeID, func(record TableIncrementalTaskLeaseRecord, found bool) (TableIncrementalTaskLeaseRecord, error) {
		if !found || record.RunID != runID || record.PlanNodeID != planNodeID || record.Token != token {
			return record, ErrTableIncrementalTaskLeaseFenced
		}
		if record.Completed {
			if !allowCompleted || record.CompletedWorkerID != workerID { return record, ErrTableIncrementalTaskLeaseFenced }
		} else if record.WorkerID != workerID || !record.ExpiresAt.After(now) {
			return record, ErrTableIncrementalTaskLeaseFenced
		}
		return record, publish()
	})
}

func (s *FileTableIncrementalTaskLeaseStore) Complete(lease TableIncrementalTaskLease, now time.Time) error {
	if s == nil { return fmt.Errorf("task lease store is nil") }
	return s.withLockedRecord(lease.RunID, lease.PlanNodeID, func(record TableIncrementalTaskLeaseRecord, found bool) (TableIncrementalTaskLeaseRecord, error) {
		if !found { return record, ErrTableIncrementalTaskLeaseFenced }
		if record.Completed {
			if taskLeaseCompletedRecordMatches(record, lease) { return record, nil }
			return record, ErrTableIncrementalTaskLeaseFenced
		}
		if !taskLeaseRecordMatches(record, lease) { return record, ErrTableIncrementalTaskLeaseFenced }
		if !record.ExpiresAt.After(now) { return record, ErrTableIncrementalTaskLeaseExpired }
		record.CompletedWorkerID = lease.WorkerID
		record.CompletedLeaseExpiresAt = lease.ExpiresAt
		record.WorkerID = ""
		record.ExpiresAt = time.Time{}
		record.Completed = true
		record.UpdatedAt = now
		return record, nil
	})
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
	if next != record {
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
	if errors.Is(err, os.ErrNotExist) { return TableIncrementalTaskLeaseRecord{}, false, nil }
	if err != nil { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("read task lease record: %w", err) }
	if len(data) > 64*1024 { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("task lease record exceeds size limit") }
	var envelope taskLeaseFileEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("decode task lease envelope: %w", err) }
	if envelope.Version != 1 { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("unsupported task lease record version %d", envelope.Version) }
	sum := sha256.Sum256(envelope.Payload)
	if hex.EncodeToString(sum[:]) != envelope.Checksum { return TableIncrementalTaskLeaseRecord{}, false, fmt.Errorf("task lease checksum mismatch") }
	var record TableIncrementalTaskLeaseRecord
	if err := json.Unmarshal(envelope.Payload, &record); err != nil { return record, false, fmt.Errorf("decode task lease payload: %w", err) }
	if record.RunID != runID || record.PlanNodeID != planNodeID || record.Token == 0 || record.UpdatedAt.IsZero() ||
		(record.Completed && (record.WorkerID != "" || !record.ExpiresAt.IsZero() ||
			((record.CompletedWorkerID == "") != record.CompletedLeaseExpiresAt.IsZero()))) ||
		(!record.Completed && (record.WorkerID == "" || record.ExpiresAt.IsZero() || record.CompletedWorkerID != "" || !record.CompletedLeaseExpiresAt.IsZero())) {
		return record, false, fmt.Errorf("task lease record identity or ownership metadata is invalid")
	}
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
	if err := syncOpenedDirectory(dir); err != nil { return fmt.Errorf("sync task lease directory: %w", err) }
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

func taskLeaseCompletedRecordMatches(record TableIncrementalTaskLeaseRecord, lease TableIncrementalTaskLease) bool {
	return record.Completed && record.RunID == lease.RunID && record.PlanNodeID == lease.PlanNodeID &&
		record.CompletedWorkerID == lease.WorkerID && record.Token == lease.Token &&
		record.CompletedLeaseExpiresAt.Equal(lease.ExpiresAt)
}


// ClaimReadyTaskWithLeaseStore obtains ownership from a shared lease store
// before changing this executor's local scheduler view. The store, not this
// run's mutex, is the authority when multiple executors compete.
func (r *TableIncrementalExecutionRun) ClaimReadyTaskWithLeaseStore(store TableIncrementalTaskLeaseStore, workerID string, duration time.Duration) (TableIncrementalTaskLease, bool, error) {
	if r == nil || store == nil { return TableIncrementalTaskLease{}, false, fmt.Errorf("execution run and shared task lease store are required") }
	if workerID == "" || duration <= 0 { return TableIncrementalTaskLease{}, false, fmt.Errorf("worker ID and positive lease duration are required") }
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.snapshot.State == TableIncrementalRunCancelled || r.snapshot.State == TableIncrementalRunSucceeded || r.snapshot.State == TableIncrementalRunFailed {
		return TableIncrementalTaskLease{}, false, nil
	}
	now := time.Now().UTC()
	// Reuse the run's scheduler indexes rather than scanning and sorting the
	// complete task snapshot on every shared-store claim. Expired leases retain
	// priority, and both candidate classes remain deterministic by task ID.
	expiredIndices := r.expiredLeaseTaskIndicesLocked(now, len(r.snapshot.Tasks))
	candidates := make([]string, 0, len(expiredIndices)+len(r.readyTaskIDs))
	for _, index := range expiredIndices {
		candidates = append(candidates, r.snapshot.Tasks[index].PlanNodeID)
	}
	for _, id := range r.readyTaskIDs {
		index, ok := r.taskIndex[id]
		if ok && r.snapshot.Tasks[index].State == TableIncrementalTaskReady {
			candidates = append(candidates, id)
		}
	}
	for _, id := range candidates {
		status := &r.snapshot.Tasks[r.taskIndex[id]]
		if status.Attempt == int(^uint(0)>>1) { return TableIncrementalTaskLease{}, false, fmt.Errorf("task %q attempt counter exhausted", id) }
		lease, err := store.Acquire(r.snapshot.RunID, id, workerID, now, duration)
		if errors.Is(err, ErrTableIncrementalTaskLeaseHeld) { continue }
		if err != nil { return TableIncrementalTaskLease{}, false, err }
		// Route the transition through the scheduler's indexed state
		// machinery. Directly assigning State leaves stateCounts and the
		// ready-task index stale, which can corrupt run completion decisions.
		r.setTaskStateLocked(r.taskIndex[id], TableIncrementalTaskRunning)
		status.Attempt++
		status.Error = ""
		status.StartedAt = &now
		status.FinishedAt = nil
		status.LeaseOwner = workerID
		status.LeaseToken = lease.Token
		expires := lease.ExpiresAt
		status.LeaseExpiresAt = &expires
		r.pushLeaseExpiryLocked(status)
		r.snapshot.UpdatedAt = now
		r.updateRunStateLocked()
		return lease, true, nil
	}
	return TableIncrementalTaskLease{}, false, nil
}

// RenewTaskLeaseWithStore renews the shared record and mirrors its expiry into
// the local snapshot. The caller must retain the returned lease value.
func (r *TableIncrementalExecutionRun) RenewTaskLeaseWithStore(store TableIncrementalTaskLeaseStore, lease TableIncrementalTaskLease, duration time.Duration) (TableIncrementalTaskLease, error) {
	if r == nil || store == nil { return TableIncrementalTaskLease{}, fmt.Errorf("execution run and shared task lease store are required") }
	r.mu.Lock()
	defer r.mu.Unlock()
	index, ok := r.taskIndex[lease.PlanNodeID]
	if !ok { return TableIncrementalTaskLease{}, fmt.Errorf("unknown task %q", lease.PlanNodeID) }
	status := &r.snapshot.Tasks[index]
	if r.snapshot.RunID != lease.RunID || status.State != TableIncrementalTaskRunning || status.LeaseOwner != lease.WorkerID || status.LeaseToken != lease.Token {
		return TableIncrementalTaskLease{}, ErrTableIncrementalTaskLeaseFenced
	}
	renewed, err := store.Renew(lease, time.Now().UTC(), duration)
	if err != nil { return TableIncrementalTaskLease{}, err }
	expires := renewed.ExpiresAt
	status.LeaseExpiresAt = &expires
	// Keep the local expiry heap in sync with the authoritative shared lease.
	// The previous entry is intentionally left stale; heap lookup discards it
	// by comparing its token/expiry against the current task snapshot.
	r.pushLeaseExpiryLocked(status)
	r.snapshot.UpdatedAt = time.Now().UTC()
	return renewed, nil
}

// CompleteTaskWithLeaseStore checks the shared authority before applying the
// local state transition. External side effects still need sink-side atomic
// fencing; a read check alone cannot make an arbitrary remote write atomic.
func (r *TableIncrementalExecutionRun) CompleteTaskWithLeaseStore(store TableIncrementalTaskLeaseStore, lease TableIncrementalTaskLease, taskErr error) error {
	if r == nil || store == nil { return fmt.Errorf("execution run and shared task lease store are required") }
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	if lease.RunID != r.snapshot.RunID { return fmt.Errorf("task lease run ID mismatch") }
	index, ok := r.taskIndex[lease.PlanNodeID]
	if !ok { return fmt.Errorf("unknown task %q", lease.PlanNodeID) }
	status := &r.snapshot.Tasks[index]
	if status.State != TableIncrementalTaskRunning || status.LeaseOwner != lease.WorkerID ||
		status.LeaseToken != lease.Token || status.LeaseExpiresAt == nil {
		return fmt.Errorf("%w: task %q lease has been superseded", ErrTableIncrementalTaskLeaseFenced, lease.PlanNodeID)
	}
	// The shared store performs the authoritative expiry/fencing check and
	// terminal transition atomically with respect to another executor's Acquire.
	if err := store.Complete(lease, now); err != nil { return err }
	status.FinishedAt = &now
	status.LeaseOwner = ""
	status.LeaseToken = 0
	status.LeaseExpiresAt = nil
	if taskErr != nil {
		r.setTaskStateLocked(r.taskIndex[lease.PlanNodeID], TableIncrementalTaskFailed)
		status.Error = taskErr.Error()
		r.skipDescendantsLocked(lease.PlanNodeID, now)
	} else {
		r.setTaskStateLocked(r.taskIndex[lease.PlanNodeID], TableIncrementalTaskSucceeded)
		status.Error = ""
	}
	if r.snapshot.State != TableIncrementalRunCancelled && taskErr == nil {
		r.refreshDependentsLocked(lease.PlanNodeID, now)
	}
	r.snapshot.UpdatedAt = now
	r.updateRunStateLocked()
	return nil
}
