package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const (
	incrementalExecutionFileStoreVersion = 2
	maxIncrementalExecutionSnapshotSize = 64 << 20
)

type incrementalExecutionFileEnvelope struct {
	Version  int             `json:"version"`
	Revision uint64          `json:"revision,omitempty"`
	Payload  json.RawMessage `json:"payload"`
	Checksum string          `json:"checksum"`
}

// TableIncrementalExecutionFileStore persists checksummed snapshots. Revision
// operations are serialized within this store instance; separate processes
// must coordinate externally until a portable inter-process lock is provided.
type TableIncrementalExecutionFileStore struct {
	mu sync.Mutex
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
	if s == nil { return fmt.Errorf("execution snapshot store is nil") }
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.loadEnvelopeLocked(snapshot.RunID)
	if err != nil && !os.IsNotExist(err) { return err }
	revision := uint64(1)
	if err == nil { revision = current.Revision + 1 }
	return s.saveLocked(snapshot, revision)
}

// SaveIfRevision writes only when expectedRevision is the currently stored
// revision. A missing snapshot has revision zero. It returns the new revision.
func (s *TableIncrementalExecutionFileStore) SaveIfRevision(snapshot TableIncrementalExecutionRunSnapshot, expectedRevision uint64) (uint64, error) {
	if s == nil { return 0, fmt.Errorf("execution snapshot store is nil") }
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.loadEnvelopeLocked(snapshot.RunID)
	if err != nil && !os.IsNotExist(err) { return 0, err }
	actual := uint64(0)
	if err == nil { actual = current.Revision }
	if actual != expectedRevision {
		return actual, fmt.Errorf("execution snapshot revision conflict: expected %d, found %d", expectedRevision, actual)
	}
	next := actual + 1
	if err := s.saveLocked(snapshot, next); err != nil { return actual, err }
	return next, nil
}

func (s *TableIncrementalExecutionFileStore) saveLocked(snapshot TableIncrementalExecutionRunSnapshot, revision uint64) error {
	if snapshot.RunID == "" { return fmt.Errorf("snapshot run ID must not be empty") }
	if err := validateIncrementalRunSnapshot(snapshot); err != nil {
		return fmt.Errorf("invalid execution snapshot: %w", err)
	}
	payload, err := json.Marshal(snapshot)
	if err != nil { return fmt.Errorf("marshal execution snapshot: %w", err) }
	sum := sha256.Sum256(payload)
	data, err := json.Marshal(incrementalExecutionFileEnvelope{
		Version: incrementalExecutionFileStoreVersion,
		Revision: revision,
		Payload: payload,
		Checksum: hex.EncodeToString(sum[:]),
	})
	if err != nil { return fmt.Errorf("marshal execution snapshot envelope: %w", err) }
	if err := os.MkdirAll(s.directory, 0o700); err != nil { return fmt.Errorf("create execution snapshot directory: %w", err) }
	temp, err := os.CreateTemp(s.directory, ".checkpoint-*.tmp")
	if err != nil { return fmt.Errorf("create execution snapshot temporary file: %w", err) }
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil { temp.Close(); return fmt.Errorf("set execution snapshot permissions: %w", err) }
	if _, err := temp.Write(data); err != nil { temp.Close(); return fmt.Errorf("write execution snapshot: %w", err) }
	if err := temp.Sync(); err != nil { temp.Close(); return fmt.Errorf("sync execution snapshot: %w", err) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close execution snapshot: %w", err) }
	if err := os.Rename(tempName, s.snapshotPath(snapshot.RunID)); err != nil { return fmt.Errorf("publish execution snapshot: %w", err) }
	return syncDirectory(s.directory)
}

func (s *TableIncrementalExecutionFileStore) Load(runID string) (TableIncrementalExecutionRunSnapshot, error) {
	snapshot, _, err := s.LoadVersioned(runID)
	return snapshot, err
}

// LoadVersioned returns a detached snapshot and its monotonically increasing
// revision. Legacy version-1 files are read as revision zero.
func (s *TableIncrementalExecutionFileStore) LoadVersioned(runID string) (TableIncrementalExecutionRunSnapshot, uint64, error) {
	if s == nil { return TableIncrementalExecutionRunSnapshot{}, 0, fmt.Errorf("execution snapshot store is nil") }
	if runID == "" { return TableIncrementalExecutionRunSnapshot{}, 0, fmt.Errorf("execution run ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	envelope, err := s.loadEnvelopeLocked(runID)
	if err != nil { return TableIncrementalExecutionRunSnapshot{}, 0, err }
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
	if runID == "" { return incrementalExecutionFileEnvelope{}, fmt.Errorf("execution run ID must not be empty") }
	data, err := os.ReadFile(s.snapshotPath(runID))
	if err != nil {
		if os.IsNotExist(err) { return incrementalExecutionFileEnvelope{}, os.ErrNotExist }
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
	if err != nil { return fmt.Errorf("open execution snapshot directory for sync: %w", err) }
	defer dir.Close()
	if err := dir.Sync(); err != nil { return fmt.Errorf("sync execution snapshot directory: %w", err) }
	return nil
}
