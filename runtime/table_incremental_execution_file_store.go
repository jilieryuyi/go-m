package runtime

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	incrementalExecutionFileStoreVersion = 2
	maxIncrementalExecutionSnapshotSize  = 64 << 20
	incrementalExecutionLockWait         = 10 * time.Second
	incrementalExecutionLockPoll         = 10 * time.Millisecond
)

type incrementalExecutionFileEnvelope struct {
	Version  int             `json:"version"`
	Revision uint64          `json:"revision,omitempty"`
	Payload  json.RawMessage `json:"payload"`
	Checksum string          `json:"checksum"`
}

// TableIncrementalExecutionFileStore persists checksummed snapshots. Revision
// operations are serialized within the instance and by a per-run lock file
// across cooperating processes on filesystems with atomic exclusive creation.
type TableIncrementalExecutionFileStore struct {
	mu        sync.Mutex
	directory string
}

func NewTableIncrementalExecutionFileStore(directory string) (*TableIncrementalExecutionFileStore, error) {
	if directory == "" {
		return nil, fmt.Errorf("execution snapshot directory must not be empty")
	}
	return &TableIncrementalExecutionFileStore{directory: filepath.Clean(directory)}, nil
}

// Save atomically replaces the latest snapshot and advances its revision.
func (s *TableIncrementalExecutionFileStore) Save(snapshot TableIncrementalExecutionRunSnapshot) error {
	if s == nil {
		return fmt.Errorf("execution snapshot store is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(snapshot.RunID)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := s.loadEnvelopeLocked(snapshot.RunID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	revision := uint64(1)
	if err == nil {
		if current.Revision == ^uint64(0) {
			return fmt.Errorf("execution snapshot revision exhausted")
		}
		revision = current.Revision + 1
	}
	return s.saveLocked(snapshot, revision)
}

// SaveIfRevision writes only when expectedRevision is the currently stored
// revision. A missing snapshot has revision zero. It returns the new revision.
func (s *TableIncrementalExecutionFileStore) SaveIfRevision(snapshot TableIncrementalExecutionRunSnapshot, expectedRevision uint64) (uint64, error) {
	if s == nil {
		return 0, fmt.Errorf("execution snapshot store is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(snapshot.RunID)
	if err != nil {
		return 0, err
	}
	defer unlock()
	current, err := s.loadEnvelopeLocked(snapshot.RunID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	actual := uint64(0)
	if err == nil {
		actual = current.Revision
	}
	if actual != expectedRevision {
		return actual, fmt.Errorf("%w: expected %d, found %d", ErrTableIncrementalExecutionSnapshotConflict, expectedRevision, actual)
	}
	if actual == ^uint64(0) {
		return actual, fmt.Errorf("execution snapshot revision exhausted")
	}
	next := actual + 1
	if err := s.saveLocked(snapshot, next); err != nil {
		return actual, err
	}
	return next, nil
}

func (s *TableIncrementalExecutionFileStore) saveLocked(snapshot TableIncrementalExecutionRunSnapshot, revision uint64) error {
	if snapshot.RunID == "" {
		return fmt.Errorf("snapshot run ID must not be empty")
	}
	if err := validateIncrementalRunSnapshot(snapshot); err != nil {
		return fmt.Errorf("invalid execution snapshot: %w", err)
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("marshal execution snapshot: %w", err)
	}
	sum := sha256.Sum256(payload)
	data, err := json.Marshal(incrementalExecutionFileEnvelope{
		Version:  incrementalExecutionFileStoreVersion,
		Revision: revision,
		Payload:  payload,
		Checksum: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		return fmt.Errorf("marshal execution snapshot envelope: %w", err)
	}
	if err := os.MkdirAll(s.directory, 0o700); err != nil {
		return fmt.Errorf("create execution snapshot directory: %w", err)
	}
	if err := s.writeHistoryLocked(snapshot.RunID, revision, data); err != nil {
		return err
	}
	temp, err := os.CreateTemp(s.directory, ".checkpoint-*.tmp")
	if err != nil {
		return fmt.Errorf("create execution snapshot temporary file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("set execution snapshot permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write execution snapshot: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync execution snapshot: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close execution snapshot: %w", err)
	}
	if err := os.Rename(tempName, s.snapshotPath(snapshot.RunID)); err != nil {
		return fmt.Errorf("publish execution snapshot: %w", err)
	}
	return syncDirectory(s.directory)
}

func (s *TableIncrementalExecutionFileStore) Load(runID string) (TableIncrementalExecutionRunSnapshot, error) {
	snapshot, _, err := s.LoadVersioned(runID)
	return snapshot, err
}

// LoadVersioned returns a detached snapshot and its monotonically increasing
// revision. Legacy version-1 files are read as revision zero.
func (s *TableIncrementalExecutionFileStore) LoadVersioned(runID string) (TableIncrementalExecutionRunSnapshot, uint64, error) {
	if s == nil {
		return TableIncrementalExecutionRunSnapshot{}, 0, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return TableIncrementalExecutionRunSnapshot{}, 0, fmt.Errorf("execution run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil {
		return TableIncrementalExecutionRunSnapshot{}, 0, err
	}
	defer unlock()
	envelope, err := s.loadEnvelopeLocked(runID)
	if err != nil {
		return TableIncrementalExecutionRunSnapshot{}, 0, err
	}
	var snapshot TableIncrementalExecutionRunSnapshot
	if err := json.Unmarshal(envelope.Payload, &snapshot); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, 0, fmt.Errorf("decode execution snapshot: %w", err)
	}
	if snapshot.RunID != runID {
		return TableIncrementalExecutionRunSnapshot{}, 0, fmt.Errorf("execution snapshot run ID mismatch: requested %q, stored %q", runID, snapshot.RunID)
	}
	if err := validateIncrementalRunSnapshot(snapshot); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, 0, fmt.Errorf("invalid stored execution snapshot: %w", err)
	}
	return cloneIncrementalRunSnapshot(snapshot), envelope.Revision, nil
}

func (s *TableIncrementalExecutionFileStore) loadEnvelopeLocked(runID string) (incrementalExecutionFileEnvelope, error) {
	if runID == "" {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("execution run ID must not be empty")
	}
	data, err := os.ReadFile(s.snapshotPath(runID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return incrementalExecutionFileEnvelope{}, os.ErrNotExist
		}
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("read execution snapshot: %w", err)
	}
	if len(data) > maxIncrementalExecutionSnapshotSize {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("execution snapshot exceeds %d bytes", maxIncrementalExecutionSnapshotSize)
	}
	var envelope incrementalExecutionFileEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("decode execution snapshot envelope: %w", err)
	}
	if envelope.Version != 1 && envelope.Version != incrementalExecutionFileStoreVersion {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("unsupported execution snapshot file version %d", envelope.Version)
	}
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("execution snapshot checksum mismatch")
	}
	return envelope, nil
}

func (s *TableIncrementalExecutionFileStore) snapshotPath(runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(s.directory, hex.EncodeToString(sum[:])+".json")
}

func syncDirectory(directory string) error {
	dir, err := os.Open(directory)
	if err != nil {
		return fmt.Errorf("open execution snapshot directory for sync: %w", err)
	}
	if err := syncOpenedDirectory(dir); err != nil {
		return fmt.Errorf("sync execution snapshot directory: %w", err)
	}
	return nil
}

// TableIncrementalExecutionFileLockInfo is diagnostic metadata for an
// outstanding cross-process lock. LockID identifies one exact lock instance;
// it is not a lease and must not be used to infer process liveness.
type TableIncrementalExecutionFileLockInfo struct {
	Version   int       `json:"version"`
	LockID    string    `json:"lockId"`
	PID       int       `json:"pid"`
	Hostname  string    `json:"hostname,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// InspectRunLock reads lock metadata without acquiring or changing the lock.
// os.ErrNotExist means no lock is currently present.
func validateExecutionFileLockInfo(info TableIncrementalExecutionFileLockInfo) error {
	if info.Version != 1 {
		return fmt.Errorf("execution lock metadata version is invalid: %d", info.Version)
	}
	lockID, err := hex.DecodeString(info.LockID)
	if err != nil || len(lockID) != 16 {
		return fmt.Errorf("execution lock metadata ID must be 32 hexadecimal characters")
	}
	if info.PID <= 0 {
		return fmt.Errorf("execution lock metadata process ID must be positive")
	}
	if strings.TrimSpace(info.Hostname) != info.Hostname {
		return fmt.Errorf("execution lock metadata hostname is not normalized")
	}
	if info.CreatedAt.IsZero() {
		return fmt.Errorf("execution lock metadata creation time is missing")
	}
	return nil
}

func (s *TableIncrementalExecutionFileStore) InspectRunLock(runID string) (TableIncrementalExecutionFileLockInfo, error) {
	if s == nil {
		return TableIncrementalExecutionFileLockInfo{}, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return TableIncrementalExecutionFileLockInfo{}, fmt.Errorf("execution run ID must not be empty")
	}
	data, err := os.ReadFile(s.snapshotPath(runID) + ".lock")
	if err != nil {
		return TableIncrementalExecutionFileLockInfo{}, err
	}
	return decodeExecutionFileLockInfo(data)
}

// decodeExecutionFileLockInfo validates one complete lock metadata document.
// It is shared by inspection and unlock so ownership checks use the same strict
// format validation as the public diagnostic API.
func decodeExecutionFileLockInfo(data []byte) (TableIncrementalExecutionFileLockInfo, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var info TableIncrementalExecutionFileLockInfo
	if err := decoder.Decode(&info); err != nil {
		return TableIncrementalExecutionFileLockInfo{}, fmt.Errorf("decode execution lock metadata: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return TableIncrementalExecutionFileLockInfo{}, fmt.Errorf("decode execution lock metadata: trailing JSON value")
		}
		return TableIncrementalExecutionFileLockInfo{}, fmt.Errorf("decode execution lock metadata: trailing data: %w", err)
	}
	if err := validateExecutionFileLockInfo(info); err != nil {
		return TableIncrementalExecutionFileLockInfo{}, err
	}
	return info, nil
}

// acquireRunLock coordinates independent store instances and processes on
// filesystems that provide atomic O_EXCL creation. Locks are intentionally not
// stolen automatically: a crashed writer can leave a stale lock that requires
// operator inspection and removal.
func (s *TableIncrementalExecutionFileStore) acquireRunLock(runID string) (func(), error) {
	if runID == "" {
		return nil, fmt.Errorf("execution run ID must not be empty")
	}
	if err := os.MkdirAll(s.directory, 0o700); err != nil {
		return nil, fmt.Errorf("create execution snapshot directory for lock: %w", err)
	}
	lockPath := s.snapshotPath(runID) + ".lock"
	deadline := time.Now().Add(incrementalExecutionLockWait)
	for {
		lockIDBytes := make([]byte, 16)
		if _, err := rand.Read(lockIDBytes); err != nil {
			return nil, fmt.Errorf("generate execution lock ID: %w", err)
		}
		hostname, _ := os.Hostname()
		info := TableIncrementalExecutionFileLockInfo{
			Version: 1, LockID: hex.EncodeToString(lockIDBytes), PID: os.Getpid(),
			Hostname: hostname, CreatedAt: time.Now().UTC(),
		}
		data, err := json.Marshal(info)
		if err != nil {
			return nil, fmt.Errorf("encode execution lock metadata: %w", err)
		}
		file, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, writeErr := file.Write(data)
			if writeErr == nil {
				writeErr = file.Sync()
			}
			closeErr := file.Close()
			if writeErr != nil || closeErr != nil {
				_ = os.Remove(lockPath)
				if writeErr != nil {
					return nil, fmt.Errorf("write execution checkpoint lock: %w", writeErr)
				}
				return nil, fmt.Errorf("close execution checkpoint lock: %w", closeErr)
			}
			return func() {
				// Rename atomically claims the pathname before inspecting ownership.
				// Compare the persisted random lock ID, not only the filesystem file
				// identity: rewriting a lock in place (for example with O_TRUNC)
				// preserves its inode but transfers ownership to the new metadata.
				releasedPath := lockPath + ".release." + info.LockID
				if err := os.Rename(lockPath, releasedPath); err != nil {
					return
				}
				releasedData, readErr := os.ReadFile(releasedPath)
				releasedInfo, decodeErr := decodeExecutionFileLockInfo(releasedData)
				if readErr == nil && decodeErr == nil && releasedInfo.LockID == info.LockID {
					_ = os.Remove(releasedPath)
					return
				}
				// A different or uninspectable lock was moved aside. Restore it
				// only when the canonical path is still absent; never overwrite a
				// new owner. If restoration loses that race, preserve the release
				// file for operator inspection rather than deleting another lock.
				if err := os.Link(releasedPath, lockPath); err == nil {
					_ = os.Remove(releasedPath)
				}
			}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("acquire execution checkpoint lock: %w", err)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for execution checkpoint lock for run %q; inspect lock metadata at %q before removing it", runID, lockPath)
		}
		time.Sleep(incrementalExecutionLockPoll)
	}
}

// LoadRevision loads and validates one immutable historical checkpoint.
func (s *TableIncrementalExecutionFileStore) LoadRevision(runID string, revision uint64) (TableIncrementalExecutionRunSnapshot, error) {
	if s == nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil {
		return TableIncrementalExecutionRunSnapshot{}, err
	}
	defer unlock()
	path := s.historyPath(runID, revision)
	data, err := os.ReadFile(path)
	if err != nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("read historical execution snapshot revision %d: %w", revision, err)
	}
	envelope, err := decodeIncrementalExecutionEnvelope(data)
	if err != nil {
		return TableIncrementalExecutionRunSnapshot{}, err
	}
	if envelope.Revision != revision {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("historical checkpoint revision mismatch: requested %d, stored %d", revision, envelope.Revision)
	}
	var snapshot TableIncrementalExecutionRunSnapshot
	if err := json.Unmarshal(envelope.Payload, &snapshot); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("decode historical execution snapshot: %w", err)
	}
	if snapshot.RunID != runID {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("historical checkpoint run ID mismatch")
	}
	if err := validateIncrementalRunSnapshot(snapshot); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("invalid historical execution snapshot: %w", err)
	}
	return cloneIncrementalRunSnapshot(snapshot), nil
}

// ListRevisions returns the available historical revisions in ascending order.
func (s *TableIncrementalExecutionFileStore) ListRevisions(runID string) ([]uint64, error) {
	if s == nil {
		return nil, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return nil, fmt.Errorf("execution run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	entries, err := os.ReadDir(s.historyDirectory(runID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []uint64{}, nil
		}
		return nil, fmt.Errorf("list historical execution snapshots: %w", err)
	}
	revisions := make([]uint64, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		value := entry.Name()[:len(entry.Name())-len(".json")]
		revision, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			continue
		}
		if _, err := s.readValidatedHistorySnapshotLocked(runID, revision); err != nil {
			return nil, err
		}
		revisions = append(revisions, revision)
	}
	sort.Slice(revisions, func(i, j int) bool { return revisions[i] < revisions[j] })
	return revisions, nil
}

// RestoreRevision publishes a historical snapshot as a new latest revision.
// It never rewinds the revision counter and uses expectedCurrentRevision as a
// compare-and-swap guard against overwriting a concurrent update.
func (s *TableIncrementalExecutionFileStore) RestoreRevision(runID string, historicalRevision, expectedCurrentRevision uint64) (uint64, error) {
	snapshot, err := s.LoadRevision(runID, historicalRevision)
	if err != nil {
		return 0, err
	}
	return s.SaveIfRevision(snapshot, expectedCurrentRevision)
}

func (s *TableIncrementalExecutionFileStore) historyDirectory(runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(s.directory, "history", hex.EncodeToString(sum[:]))
}

func (s *TableIncrementalExecutionFileStore) historyPath(runID string, revision uint64) string {
	return filepath.Join(s.historyDirectory(runID), fmt.Sprintf("%020d.json", revision))
}

func (s *TableIncrementalExecutionFileStore) writeHistoryLocked(runID string, revision uint64, data []byte) error {
	directory := s.historyDirectory(runID)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create checkpoint history directory: %w", err)
	}
	path := s.historyPath(runID, revision)
	if existing, err := os.ReadFile(path); err == nil {
		if bytes.Equal(existing, data) {
			return nil
		}
		return fmt.Errorf("historical checkpoint revision %d already exists with different content", revision)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect historical checkpoint: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".history-*.tmp")
	if err != nil {
		return fmt.Errorf("create historical checkpoint temporary file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("set historical checkpoint permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write historical checkpoint: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync historical checkpoint: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close historical checkpoint: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("publish historical checkpoint: %w", err)
	}
	return syncDirectory(directory)
}

func (s *TableIncrementalExecutionFileStore) readHistoryEnvelope(runID string, revision uint64) (incrementalExecutionFileEnvelope, error) {
	data, err := os.ReadFile(s.historyPath(runID, revision))
	if err != nil {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("read historical checkpoint revision %d: %w", revision, err)
	}
	envelope, err := decodeIncrementalExecutionEnvelope(data)
	if err != nil {
		return incrementalExecutionFileEnvelope{}, err
	}
	if envelope.Revision != revision {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("historical checkpoint revision mismatch: requested %d, stored %d", revision, envelope.Revision)
	}
	return envelope, nil
}

func decodeIncrementalExecutionEnvelope(data []byte) (incrementalExecutionFileEnvelope, error) {
	if len(data) > maxIncrementalExecutionSnapshotSize {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("execution snapshot exceeds %d bytes", maxIncrementalExecutionSnapshotSize)
	}
	var envelope incrementalExecutionFileEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("decode execution snapshot envelope: %w", err)
	}
	if envelope.Version != 1 && envelope.Version != incrementalExecutionFileStoreVersion {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("unsupported execution snapshot file version %d", envelope.Version)
	}
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return incrementalExecutionFileEnvelope{}, fmt.Errorf("execution snapshot checksum mismatch")
	}
	return envelope, nil
}

// TableIncrementalExecutionCheckpointAudit summarizes a validated checkpoint set.
type TableIncrementalExecutionCheckpointAudit struct {
	LatestRevision   uint64
	HistoryRevisions []uint64
	HistoryCount     int
	// UnpublishedRevisions are valid history files newer than the latest
	// snapshot pointer. They can remain after a crash between history and
	// latest-snapshot publication.
	UnpublishedRevisions []uint64
}

// Audit validates the latest checkpoint and every retained historical snapshot.
func (s *TableIncrementalExecutionFileStore) Audit(runID string) (TableIncrementalExecutionCheckpointAudit, error) {
	if s == nil {
		return TableIncrementalExecutionCheckpointAudit{}, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return TableIncrementalExecutionCheckpointAudit{}, fmt.Errorf("execution run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil {
		return TableIncrementalExecutionCheckpointAudit{}, err
	}
	defer unlock()
	latest, err := s.loadEnvelopeLocked(runID)
	if err != nil {
		return TableIncrementalExecutionCheckpointAudit{}, err
	}
	if _, err := decodeAndValidateIncrementalSnapshot(runID, latest); err != nil {
		return TableIncrementalExecutionCheckpointAudit{}, fmt.Errorf("audit latest checkpoint: %w", err)
	}
	revisions, err := s.listRevisionsLocked(runID)
	if err != nil {
		return TableIncrementalExecutionCheckpointAudit{}, err
	}
	if err := validateCheckpointRevisionSequence(revisions); err != nil {
		return TableIncrementalExecutionCheckpointAudit{}, fmt.Errorf("audit checkpoint history: %w", err)
	}
	if latest.Revision > 0 {
		found := false
		for _, revision := range revisions {
			if revision == latest.Revision {
				found = true
				break
			}
		}
		if !found {
			return TableIncrementalExecutionCheckpointAudit{}, fmt.Errorf("latest revision %d is missing from checkpoint history", latest.Revision)
		}
	}
	unpublished := make([]uint64, 0)
	for _, revision := range revisions {
		if revision > latest.Revision {
			unpublished = append(unpublished, revision)
		}
	}
	return TableIncrementalExecutionCheckpointAudit{
		LatestRevision:       latest.Revision,
		HistoryRevisions:     revisions,
		HistoryCount:         len(revisions),
		UnpublishedRevisions: unpublished,
	}, nil
}

// RepairUnpublishedHistory removes only validated history revisions newer than
// the latest published snapshot. Such files can be left by a crash after the
// immutable history write but before the latest snapshot was atomically
// replaced. The latest revision and all published history are preserved.
func (s *TableIncrementalExecutionFileStore) RepairUnpublishedHistory(runID string) ([]uint64, error) {
	if s == nil {
		return nil, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return nil, fmt.Errorf("execution run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	latest, err := s.loadEnvelopeLocked(runID)
	if err != nil {
		return nil, err
	}
	revisions, err := s.listRevisionsLocked(runID)
	if err != nil {
		return nil, err
	}
	if err := validateCheckpointRevisionSequence(revisions); err != nil {
		return nil, fmt.Errorf("repair checkpoint history: %w", err)
	}
	if latest.Revision > 0 {
		found := false
		for _, revision := range revisions {
			if revision == latest.Revision {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("latest revision %d is missing from checkpoint history", latest.Revision)
		}
	}
	unpublished := make([]uint64, 0)
	for _, revision := range revisions {
		if revision > latest.Revision {
			unpublished = append(unpublished, revision)
		}
	}
	for _, revision := range unpublished {
		if err := os.Remove(s.historyPath(runID, revision)); err != nil {
			return unpublished, fmt.Errorf("remove unpublished checkpoint revision %d: %w", revision, err)
		}
	}
	if len(unpublished) > 0 {
		if err := syncDirectory(s.historyDirectory(runID)); err != nil {
			return unpublished, err
		}
	}
	return unpublished, nil
}

// PruneHistory retains the newest keepLatest revisions and always protects the
// latest published revision. It validates the complete history before deleting
// anything, so corruption cannot cause a partial retention pass.
func (s *TableIncrementalExecutionFileStore) PruneHistory(runID string, keepLatest int) ([]uint64, error) {
	if s == nil {
		return nil, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return nil, fmt.Errorf("execution run ID must not be empty")
	}
	if keepLatest < 1 {
		return nil, fmt.Errorf("checkpoint history retention must keep at least one revision")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	latest, err := s.loadEnvelopeLocked(runID)
	if err != nil {
		return nil, err
	}
	revisions, err := s.listRevisionsLocked(runID)
	if err != nil {
		return nil, err
	}
	if err := validateCheckpointRevisionSequence(revisions); err != nil {
		return nil, fmt.Errorf("prune checkpoint history: %w", err)
	}
	if latest.Revision > 0 {
		found := false
		for _, revision := range revisions {
			if revision == latest.Revision {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("latest revision %d is missing from checkpoint history", latest.Revision)
		}
	}
	if len(revisions) <= keepLatest {
		return []uint64{}, nil
	}
	cut := len(revisions) - keepLatest
	removed := make([]uint64, 0, cut)
	for _, revision := range revisions[:cut] {
		if revision == latest.Revision {
			continue
		}
		removed = append(removed, revision)
	}
	for _, revision := range removed {
		if err := os.Remove(s.historyPath(runID, revision)); err != nil {
			return removed, fmt.Errorf("remove historical checkpoint revision %d: %w", revision, err)
		}
	}
	if len(removed) > 0 {
		if err := syncDirectory(s.historyDirectory(runID)); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

func (s *TableIncrementalExecutionFileStore) listRevisionsLocked(runID string) ([]uint64, error) {
	entries, err := os.ReadDir(s.historyDirectory(runID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []uint64{}, nil
		}
		return nil, fmt.Errorf("list historical execution snapshots: %w", err)
	}
	revisions := make([]uint64, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		value := entry.Name()[:len(entry.Name())-len(".json")]
		revision, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			continue
		}
		if _, err := s.readValidatedHistorySnapshotLocked(runID, revision); err != nil {
			return nil, err
		}
		revisions = append(revisions, revision)
	}
	sort.Slice(revisions, func(i, j int) bool { return revisions[i] < revisions[j] })
	return revisions, nil
}

func (s *TableIncrementalExecutionFileStore) readValidatedHistorySnapshotLocked(runID string, revision uint64) (TableIncrementalExecutionRunSnapshot, error) {
	envelope, err := s.readHistoryEnvelope(runID, revision)
	if err != nil {
		return TableIncrementalExecutionRunSnapshot{}, err
	}
	return decodeAndValidateIncrementalSnapshot(runID, envelope)
}

// validateCheckpointRevisionSequence verifies that retained immutable history
// forms one contiguous suffix. A pruned prefix is valid; an interior gap is not.
func validateCheckpointRevisionSequence(revisions []uint64) error {
	for i := 1; i < len(revisions); i++ {
		if revisions[i-1] == ^uint64(0) || revisions[i] != revisions[i-1]+1 {
			return fmt.Errorf("checkpoint history revision gap: %d is followed by %d", revisions[i-1], revisions[i])
		}
	}
	return nil
}

func decodeAndValidateIncrementalSnapshot(runID string, envelope incrementalExecutionFileEnvelope) (TableIncrementalExecutionRunSnapshot, error) {
	var snapshot TableIncrementalExecutionRunSnapshot
	if err := json.Unmarshal(envelope.Payload, &snapshot); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("decode execution snapshot: %w", err)
	}
	if snapshot.RunID != runID {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution snapshot run ID mismatch: requested %q, stored %q", runID, snapshot.RunID)
	}
	if err := validateIncrementalRunSnapshot(snapshot); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("invalid execution snapshot: %w", err)
	}
	return cloneIncrementalRunSnapshot(snapshot), nil
}

// TableIncrementalExecutionRecoveryInspection is a read-only view of artifacts
// that may remain after a process exits unexpectedly.
type TableIncrementalExecutionRecoveryInspection struct {
	LockPresent  bool
	LockContents string
	// TemporaryFiles contains only files scoped to this RunID's history directory.
	TemporaryFiles []string
	// GlobalTemporaryFiles are shared-directory artifacts. They are reported
	// for diagnostics but cannot be safely cleaned under a single RunID lock.
	GlobalTemporaryFiles []string
}

// InspectRecovery reports a lock file and recognized temporary files. The
// result is observational: callers must not infer that a lock is stale merely
// from its age, because PID namespaces and remote hosts make that unsafe.
func (s *TableIncrementalExecutionFileStore) InspectRecovery(runID string) (TableIncrementalExecutionRecoveryInspection, error) {
	if s == nil {
		return TableIncrementalExecutionRecoveryInspection{}, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return TableIncrementalExecutionRecoveryInspection{}, fmt.Errorf("execution run ID must not be empty")
	}
	report := TableIncrementalExecutionRecoveryInspection{
		TemporaryFiles:       []string{},
		GlobalTemporaryFiles: []string{},
	}
	lockPath := s.snapshotPath(runID) + ".lock"
	if data, err := os.ReadFile(lockPath); err == nil {
		report.LockPresent = true
		report.LockContents = string(data)
	} else if !errors.Is(err, os.ErrNotExist) {
		return report, fmt.Errorf("inspect execution checkpoint lock: %w", err)
	}
	for _, scope := range []struct {
		directory string
		global    bool
	}{
		{directory: s.directory, global: true},
		{directory: s.historyDirectory(runID)},
	} {
		directory := scope.directory
		entries, err := os.ReadDir(directory)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return report, fmt.Errorf("inspect checkpoint temporary files: %w", err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".checkpoint-") && strings.HasSuffix(name, ".tmp") ||
				strings.HasPrefix(name, ".history-") && strings.HasSuffix(name, ".tmp") {
				if scope.global {
					report.GlobalTemporaryFiles = append(report.GlobalTemporaryFiles, filepath.Join(directory, name))
				} else {
					report.TemporaryFiles = append(report.TemporaryFiles, filepath.Join(directory, name))
				}
			}
		}
	}
	sort.Strings(report.TemporaryFiles)
	sort.Strings(report.GlobalTemporaryFiles)
	return report, nil
}

// CleanupTemporaryFiles removes only recognized per-run history temporary files
// older than olderThan. Shared-directory temporary files are intentionally
// excluded because a RunID lock cannot protect another run's active writer.
func (s *TableIncrementalExecutionFileStore) CleanupTemporaryFiles(runID string, olderThan time.Duration) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return nil, fmt.Errorf("execution run ID must not be empty")
	}
	if olderThan <= 0 {
		return nil, fmt.Errorf("temporary-file cleanup age must be positive")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock(runID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	cutoff := time.Now().Add(-olderThan)
	removed := make([]string, 0)
	for _, directory := range []string{s.historyDirectory(runID)} {
		entries, err := os.ReadDir(directory)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return removed, fmt.Errorf("scan checkpoint temporary files: %w", err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			recognized := strings.HasPrefix(name, ".checkpoint-") && strings.HasSuffix(name, ".tmp") ||
				strings.HasPrefix(name, ".history-") && strings.HasSuffix(name, ".tmp")
			if !recognized {
				continue
			}
			path := filepath.Join(directory, name)
			info, err := entry.Info()
			if err != nil {
				return removed, fmt.Errorf("inspect temporary file %q: %w", path, err)
			}
			if !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
				continue
			}
			if err := os.Remove(path); err != nil {
				return removed, fmt.Errorf("remove temporary file %q: %w", path, err)
			}
			removed = append(removed, path)
		}
	}
	if len(removed) > 0 {
		if err := syncDirectory(s.historyDirectory(runID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return removed, err
		}
	}
	sort.Strings(removed)
	return removed, nil
}
