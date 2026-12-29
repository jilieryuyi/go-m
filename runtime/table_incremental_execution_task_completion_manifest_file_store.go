package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// FileTableIncrementalTaskCompletionManifestStore persists immutable task
// completion manifests. A manifest is published only after all operation
// journal records it names have been committed by the producer.
type FileTableIncrementalTaskCompletionManifestStore struct {
	mu sync.Mutex
	directory string
}

type taskCompletionManifestEnvelope struct {
	Version int             `json:"version"`
	Payload json.RawMessage `json:"payload"`
	Checksum string         `json:"checksum"`
}

const maxTaskCompletionManifestBytes = 4 * 1024 * 1024

func NewFileTableIncrementalTaskCompletionManifestStore(directory string) (*FileTableIncrementalTaskCompletionManifestStore, error) {
	if directory == "" {
		return nil, fmt.Errorf("task completion manifest directory must not be empty")
	}
	return &FileTableIncrementalTaskCompletionManifestStore{directory: filepath.Clean(directory)}, nil
}

func validateTaskCompletionManifest(manifest TableIncrementalTaskCompletionManifest) (TableIncrementalTaskCompletionManifest, error) {
	if manifest.RunID == "" || manifest.PlanNodeID == "" || len(manifest.OperationKeys) == 0 {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest identity and operation keys are required")
	}
	if len(manifest.OperationKeys) > 100000 {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest has too many operation keys")
	}
	keys := append([]string(nil), manifest.OperationKeys...)
	sort.Strings(keys)
	for i, key := range keys {
		if key == "" || (i > 0 && keys[i-1] == key) {
			return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest contains an empty or duplicate operation key")
		}
	}
	manifest.OperationKeys = keys
	return manifest, nil
}

// PutTaskCompletionManifest publishes a manifest exactly once. Repeating the
// same key set is idempotent; a different set for the same task is rejected.
func (s *FileTableIncrementalTaskCompletionManifestStore) PutTaskCompletionManifest(manifest TableIncrementalTaskCompletionManifest) error {
	if s == nil {
		return fmt.Errorf("task completion manifest store is nil")
	}
	manifest, err := validateTaskCompletionManifest(manifest)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if len(payload) > maxTaskCompletionManifestBytes {
		return fmt.Errorf("task completion manifest exceeds size limit")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	lockStore := &TableIncrementalExecutionFileStore{directory: s.directory}
	lockID := "task-completion-manifest:" + taskCompletionManifestKey(manifest.RunID, manifest.PlanNodeID)
	unlock, err := lockStore.acquireRunLock(lockID)
	if err != nil {
		return err
	}
	defer unlock()

	path := s.manifestPath(manifest.RunID, manifest.PlanNodeID)
	existing, err := os.ReadFile(path)
	if err == nil {
		old, decodeErr := decodeTaskCompletionManifest(existing, manifest.RunID, manifest.PlanNodeID)
		if decodeErr != nil {
			return decodeErr
		}
		if !sameTaskCompletionManifest(old, manifest) {
			return fmt.Errorf("task completion manifest is immutable")
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read task completion manifest: %w", err)
	}
	return s.writeManifest(path, payload)
}

func (s *FileTableIncrementalTaskCompletionManifestStore) LoadTaskCompletionManifest(runID, planNodeID string) (TableIncrementalTaskCompletionManifest, error) {
	if s == nil {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest store is nil")
	}
	if runID == "" || planNodeID == "" {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest identity is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lockStore := &TableIncrementalExecutionFileStore{directory: s.directory}
	lockID := "task-completion-manifest:" + taskCompletionManifestKey(runID, planNodeID)
	unlock, err := lockStore.acquireRunLock(lockID)
	if err != nil {
		return TableIncrementalTaskCompletionManifest{}, err
	}
	defer unlock()
	data, err := os.ReadFile(s.manifestPath(runID, planNodeID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("%w: run %q task %q", ErrTableIncrementalTaskCompletionManifestNotFound, runID, planNodeID)
		}
		return TableIncrementalTaskCompletionManifest{}, err
	}
	return decodeTaskCompletionManifest(data, runID, planNodeID)
}

func (s *FileTableIncrementalTaskCompletionManifestStore) manifestPath(runID, planNodeID string) string {
	sum := sha256.Sum256([]byte(taskCompletionManifestKey(runID, planNodeID)))
	return filepath.Join(s.directory, "task-completion-manifests", hex.EncodeToString(sum[:])+".json")
}

func (s *FileTableIncrementalTaskCompletionManifestStore) writeManifest(path string, payload []byte) error {
	sum := sha256.Sum256(payload)
	envelope, err := json.Marshal(taskCompletionManifestEnvelope{Version: 1, Payload: payload, Checksum: hex.EncodeToString(sum[:])})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create task completion manifest directory: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".manifest-*.tmp")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(envelope); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	return syncOpenedDirectory(dir)
}

func decodeTaskCompletionManifest(data []byte, runID, planNodeID string) (TableIncrementalTaskCompletionManifest, error) {
	if len(data) > maxTaskCompletionManifestBytes+4096 {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest exceeds size limit")
	}
	var envelope taskCompletionManifestEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("decode task completion manifest envelope: %w", err)
	}
	if envelope.Version != 1 {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("unsupported task completion manifest version %d", envelope.Version)
	}
	sum := sha256.Sum256(envelope.Payload)
	if hex.EncodeToString(sum[:]) != envelope.Checksum {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest checksum mismatch")
	}
	var manifest TableIncrementalTaskCompletionManifest
	if err := json.Unmarshal(envelope.Payload, &manifest); err != nil {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("decode task completion manifest: %w", err)
	}
	manifest, err := validateTaskCompletionManifest(manifest)
	if err != nil {
		return TableIncrementalTaskCompletionManifest{}, err
	}
	if manifest.RunID != runID || manifest.PlanNodeID != planNodeID {
		return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest identity mismatch")
	}
	return manifest, nil
}

func sameTaskCompletionManifest(a, b TableIncrementalTaskCompletionManifest) bool {
	if a.RunID != b.RunID || a.PlanNodeID != b.PlanNodeID || len(a.OperationKeys) != len(b.OperationKeys) {
		return false
	}
	for i := range a.OperationKeys {
		if a.OperationKeys[i] != b.OperationKeys[i] {
			return false
		}
	}
	return true
}

var _ TableIncrementalTaskCompletionManifestStore = (*FileTableIncrementalTaskCompletionManifestStore)(nil)

