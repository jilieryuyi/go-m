package runtime

import (
	"errors"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// TableIncrementalExecutionCombinedFileStore durably stores the run snapshot
// and its lineage revision as one checksummed file. CAS is serialized across
// cooperating processes by the same exclusive lock-file protocol as the
// ordinary execution file store.
type TableIncrementalExecutionCombinedFileStore struct {
	mu sync.Mutex
	directory string
}

type incrementalExecutionCombinedFileEnvelope struct {
	Version int `json:"version"`
	Payload json.RawMessage `json:"payload"`
	Checksum string `json:"checksum"`
}

func NewTableIncrementalExecutionCombinedFileStore(directory string) (*TableIncrementalExecutionCombinedFileStore, error) {
	if directory == "" {
		return nil, fmt.Errorf("combined execution checkpoint directory must not be empty")
	}
	return &TableIncrementalExecutionCombinedFileStore{directory: filepath.Clean(directory)}, nil
}

func (s *TableIncrementalExecutionCombinedFileStore) SaveCheckpoint(checkpoint TableIncrementalExecutionCheckpoint) error {
	if s == nil {
		return fmt.Errorf("combined execution checkpoint store is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock(checkpoint.Run.RunID)
	if err != nil {
		return err
	}
	defer unlock()
	previous, found, err := s.loadLocked(checkpoint.Run.RunID)
	if err != nil {
		return err
	}
	memory := NewMemoryTableIncrementalExecutionCheckpointStore()
	if found {
		memory.items[checkpoint.Run.RunID] = previous
	}
	if err := memory.saveCheckpointLocked(checkpoint); err != nil {
		return err
	}
	return s.writeLocked(memory.items[checkpoint.Run.RunID])
}

// CompareAndSwapCheckpoint atomically compares the persisted version and
// writes the next version. expectedVersion=0 is create-only.
func (s *TableIncrementalExecutionCombinedFileStore) CompareAndSwapCheckpoint(checkpoint TableIncrementalExecutionCheckpoint, expectedVersion uint64) error {
	if s == nil {
		return fmt.Errorf("combined execution checkpoint store is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock(checkpoint.Run.RunID)
	if err != nil {
		return err
	}
	defer unlock()
	previous, found, err := s.loadLocked(checkpoint.Run.RunID)
	if err != nil {
		return err
	}
	actual := uint64(0)
	if found {
		actual = previous.Version
	}
	if actual != expectedVersion {
		return fmt.Errorf("%w: checkpoint version is %d, expected %d", ErrTableIncrementalExecutionCheckpointConflict, actual, expectedVersion)
	}
	memory := NewMemoryTableIncrementalExecutionCheckpointStore()
	if found {
		memory.items[checkpoint.Run.RunID] = previous
	}
	if err := memory.saveCheckpointLocked(checkpoint); err != nil {
		return err
	}
	return s.writeLocked(memory.items[checkpoint.Run.RunID])
}

func (s *TableIncrementalExecutionCombinedFileStore) LoadCheckpoint(runID string) (TableIncrementalExecutionCheckpoint, bool, error) {
	if s == nil {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("combined execution checkpoint store is nil")
	}
	if runID == "" {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("execution run ID must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock(runID)
	if err != nil {
		return TableIncrementalExecutionCheckpoint{}, false, err
	}
	defer unlock()
	checkpoint, found, err := s.loadLocked(runID)
	if err != nil || !found {
		return TableIncrementalExecutionCheckpoint{}, found, err
	}
	return cloneTableIncrementalExecutionCheckpoint(checkpoint), true, nil
}

func (s *TableIncrementalExecutionCombinedFileStore) lock(runID string) (func(), error) {
	if runID == "" {
		return nil, fmt.Errorf("execution run ID must not be empty")
	}
	base := &TableIncrementalExecutionFileStore{directory: s.directory}
	return base.acquireRunLock(runID)
}

func (s *TableIncrementalExecutionCombinedFileStore) path(runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(s.directory, "combined", hex.EncodeToString(sum[:])+".json")
}

func (s *TableIncrementalExecutionCombinedFileStore) loadLocked(runID string) (TableIncrementalExecutionCheckpoint, bool, error) {
	path := s.path(runID)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return TableIncrementalExecutionCheckpoint{}, false, nil
		}
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("read combined execution checkpoint: %w", err)
	}
	if len(data) > maxIncrementalExecutionSnapshotSize {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("combined execution checkpoint exceeds %d bytes", maxIncrementalExecutionSnapshotSize)
	}
	var envelope incrementalExecutionCombinedFileEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("decode combined execution checkpoint envelope: %w", err)
	}
	if envelope.Version != 1 {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("unsupported combined execution checkpoint version %d", envelope.Version)
	}
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("combined execution checkpoint checksum mismatch")
	}
	var checkpoint TableIncrementalExecutionCheckpoint
	if err := json.Unmarshal(envelope.Payload, &checkpoint); err != nil {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("decode combined execution checkpoint: %w", err)
	}
	if checkpoint.Run.RunID != runID {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("combined execution checkpoint run ID mismatch")
	}
	memory := NewMemoryTableIncrementalExecutionCheckpointStore()
	validationCopy := cloneTableIncrementalExecutionCheckpoint(checkpoint)
	validationCopy.Version = 0
	if err := memory.saveCheckpointLocked(validationCopy); err != nil {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("invalid combined execution checkpoint: %w", err)
	}
	// Validation on load must not advance the persisted version.
	if checkpoint.Version == 0 {
		return TableIncrementalExecutionCheckpoint{}, false, fmt.Errorf("combined execution checkpoint has zero version")
	}
	return cloneTableIncrementalExecutionCheckpoint(checkpoint), true, nil
}

func (s *TableIncrementalExecutionCombinedFileStore) writeLocked(checkpoint TableIncrementalExecutionCheckpoint) error {
	payload, err := json.Marshal(checkpoint)
	if err != nil {
		return fmt.Errorf("marshal combined execution checkpoint: %w", err)
	}
	sum := sha256.Sum256(payload)
	data, err := json.Marshal(incrementalExecutionCombinedFileEnvelope{
		Version: 1,
		Payload: payload,
		Checksum: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		return fmt.Errorf("marshal combined execution checkpoint envelope: %w", err)
	}
	directory := filepath.Dir(s.path(checkpoint.Run.RunID))
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create combined execution checkpoint directory: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".combined-checkpoint-*.tmp")
	if err != nil {
		return fmt.Errorf("create combined execution checkpoint temporary file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set combined execution checkpoint permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write combined execution checkpoint: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync combined execution checkpoint: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close combined execution checkpoint: %w", err)
	}
	if err := os.Rename(tempName, s.path(checkpoint.Run.RunID)); err != nil {
		return fmt.Errorf("publish combined execution checkpoint: %w", err)
	}
	return syncDirectory(directory)
}

var _ TableIncrementalExecutionCheckpointCASStore = (*TableIncrementalExecutionCombinedFileStore)(nil)
