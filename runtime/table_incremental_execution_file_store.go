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
	incrementalExecutionFileStoreVersion = 1
	maxIncrementalExecutionSnapshotSize = 64 << 20
)

type incrementalExecutionFileEnvelope struct {
	Version  int             `json:"version"`
	Payload  json.RawMessage `json:"payload"`
	Checksum string          `json:"checksum"`
}

// TableIncrementalExecutionFileStore persists snapshots as checksummed JSON
// files. Writes use a same-directory temporary file and atomic rename so a
// process crash cannot expose a partially written checkpoint.
type TableIncrementalExecutionFileStore struct {
	mu sync.Mutex
	directory string
}

// NewTableIncrementalExecutionFileStore creates a file-backed snapshot store.
// The directory is created lazily by Save.
func NewTableIncrementalExecutionFileStore(directory string) (*TableIncrementalExecutionFileStore, error) {
	if directory == "" {
		return nil, fmt.Errorf("execution snapshot directory must not be empty")
	}
	return &TableIncrementalExecutionFileStore{directory: filepath.Clean(directory)}, nil
}

func (s *TableIncrementalExecutionFileStore) Save(snapshot TableIncrementalExecutionRunSnapshot) error {
	if s == nil {
		return fmt.Errorf("execution snapshot store is nil")
	}
	if err := validateIncrementalRunSnapshot(snapshot); err != nil {
		return fmt.Errorf("invalid execution snapshot: %w", err)
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("marshal execution snapshot: %w", err)
	}
	sum := sha256.Sum256(payload)
	envelope := incrementalExecutionFileEnvelope{
		Version: incrementalExecutionFileStoreVersion,
		Payload: payload,
		Checksum: hex.EncodeToString(sum[:]),
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("marshal execution snapshot envelope: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.directory, 0o700); err != nil {
		return fmt.Errorf("create execution snapshot directory: %w", err)
	}
	path := s.snapshotPath(snapshot.RunID)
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
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("publish execution snapshot: %w", err)
	}
	return syncDirectory(s.directory)
}

func (s *TableIncrementalExecutionFileStore) Load(runID string) (TableIncrementalExecutionRunSnapshot, error) {
	if s == nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution snapshot store is nil")
	}
	if runID == "" {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution run ID must not be empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.snapshotPath(runID))
	if err != nil {
		if os.IsNotExist(err) {
			return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution run %q not found", runID)
		}
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("read execution snapshot: %w", err)
	}
	if len(data) > maxIncrementalExecutionSnapshotSize {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution snapshot exceeds %d bytes", maxIncrementalExecutionSnapshotSize)
	}
	var envelope incrementalExecutionFileEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("decode execution snapshot envelope: %w", err)
	}
	if envelope.Version != incrementalExecutionFileStoreVersion {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("unsupported execution snapshot file version %d", envelope.Version)
	}
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution snapshot checksum mismatch")
	}
	var snapshot TableIncrementalExecutionRunSnapshot
	if err := json.Unmarshal(envelope.Payload, &snapshot); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("decode execution snapshot: %w", err)
	}
	if snapshot.RunID != runID {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("execution snapshot run ID mismatch: requested %q, stored %q", runID, snapshot.RunID)
	}
	if err := validateIncrementalRunSnapshot(snapshot); err != nil {
		return TableIncrementalExecutionRunSnapshot{}, fmt.Errorf("invalid stored execution snapshot: %w", err)
	}
	return cloneIncrementalRunSnapshot(snapshot), nil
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
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync execution snapshot directory: %w", err)
	}
	return nil
}
