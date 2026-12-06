package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// ResourceRecoveryTaskEventCheckpoint stores the last durably acknowledged
// event sequence for one logical consumer.
type ResourceRecoveryTaskEventCheckpoint struct {
	ConsumerID string    `json:"consumer_id"`
	Sequence   uint64    `json:"sequence"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ResourceRecoveryTaskEventCheckpointStore persists consumer progress.
// Save is monotonic: a checkpoint may advance, but never move backwards.
type ResourceRecoveryTaskEventCheckpointStore interface {
	Get(ctx context.Context, consumerID string) (ResourceRecoveryTaskEventCheckpoint, bool, error)
	Save(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error
}

// MemoryResourceRecoveryTaskEventCheckpointStore is the zero-dependency
// in-memory implementation of the checkpoint store.
type MemoryResourceRecoveryTaskEventCheckpointStore struct {
	mu          sync.RWMutex
	checkpoints map[string]ResourceRecoveryTaskEventCheckpoint
}

func NewMemoryResourceRecoveryTaskEventCheckpointStore() *MemoryResourceRecoveryTaskEventCheckpointStore {
	return &MemoryResourceRecoveryTaskEventCheckpointStore{checkpoints: make(map[string]ResourceRecoveryTaskEventCheckpoint)}
}

func (s *MemoryResourceRecoveryTaskEventCheckpointStore) Get(ctx context.Context, consumerID string) (ResourceRecoveryTaskEventCheckpoint, bool, error) {
	if s == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil event checkpoint store") }
	if ctx == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil event checkpoint context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEventCheckpoint{}, false, err }
	if consumerID == "" { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("consumer ID must not be empty") }
	s.mu.RLock()
	checkpoint, ok := s.checkpoints[consumerID]
	s.mu.RUnlock()
	return checkpoint, ok, nil
}

func (s *MemoryResourceRecoveryTaskEventCheckpointStore) Save(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if s == nil { return fmt.Errorf("nil event checkpoint store") }
	if ctx == nil { return fmt.Errorf("nil event checkpoint context") }
	if err := ctx.Err(); err != nil { return err }
	if checkpoint.ConsumerID == "" { return fmt.Errorf("consumer ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if s.checkpoints == nil { s.checkpoints = make(map[string]ResourceRecoveryTaskEventCheckpoint) }
	if previous, ok := s.checkpoints[checkpoint.ConsumerID]; ok && checkpoint.Sequence < previous.Sequence {
		return fmt.Errorf("checkpoint sequence cannot move backwards: current %d, requested %d", previous.Sequence, checkpoint.Sequence)
	}
	if checkpoint.UpdatedAt.IsZero() { checkpoint.UpdatedAt = time.Now() }
	s.checkpoints[checkpoint.ConsumerID] = checkpoint
	return nil
}

type resourceRecoveryCheckpointFile struct {
	Version     int                                             `json:"version"`
	Checkpoints map[string]ResourceRecoveryTaskEventCheckpoint `json:"checkpoints"`
}

// FileResourceRecoveryTaskEventCheckpointStore persists consumer checkpoints
// in a versioned JSON file. Concurrent use is supported through one instance;
// independent instances/processes must not write the same path concurrently.
type FileResourceRecoveryTaskEventCheckpointStore struct {
	mu sync.RWMutex
	path string
	checkpoints map[string]ResourceRecoveryTaskEventCheckpoint
}

func NewFileResourceRecoveryTaskEventCheckpointStore(path string) (*FileResourceRecoveryTaskEventCheckpointStore, error) {
	if path == "" { return nil, fmt.Errorf("event checkpoint path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve event checkpoint path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { return nil, fmt.Errorf("create event checkpoint directory: %w", err) }
	s := &FileResourceRecoveryTaskEventCheckpointStore{path:absolute, checkpoints:make(map[string]ResourceRecoveryTaskEventCheckpoint)}
	data, err := os.ReadFile(absolute)
	if err != nil && !os.IsNotExist(err) { return nil, fmt.Errorf("read event checkpoints: %w", err) }
	if err == nil {
		var snapshot resourceRecoveryCheckpointFile
		if err := json.Unmarshal(data, &snapshot); err != nil { return nil, fmt.Errorf("decode event checkpoints: %w", err) }
		if snapshot.Version != 1 { return nil, fmt.Errorf("unsupported event checkpoint version %d", snapshot.Version) }
		for id, checkpoint := range snapshot.Checkpoints {
			if id == "" || checkpoint.ConsumerID != id { return nil, fmt.Errorf("invalid event checkpoint identity %q", id) }
			s.checkpoints[id] = checkpoint
		}
	}
	if err := os.Chmod(absolute, 0600); err != nil && !os.IsNotExist(err) { return nil, fmt.Errorf("secure event checkpoint file: %w", err) }
	return s, nil
}

func (s *FileResourceRecoveryTaskEventCheckpointStore) Get(ctx context.Context, consumerID string) (ResourceRecoveryTaskEventCheckpoint, bool, error) {
	if s == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil event checkpoint store") }
	if ctx == nil { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("nil event checkpoint context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskEventCheckpoint{}, false, err }
	if consumerID == "" { return ResourceRecoveryTaskEventCheckpoint{}, false, fmt.Errorf("consumer ID must not be empty") }
	s.mu.RLock()
	checkpoint, ok := s.checkpoints[consumerID]
	s.mu.RUnlock()
	return checkpoint, ok, nil
}

func (s *FileResourceRecoveryTaskEventCheckpointStore) Save(ctx context.Context, checkpoint ResourceRecoveryTaskEventCheckpoint) error {
	if s == nil { return fmt.Errorf("nil event checkpoint store") }
	if ctx == nil { return fmt.Errorf("nil event checkpoint context") }
	if err := ctx.Err(); err != nil { return err }
	if checkpoint.ConsumerID == "" { return fmt.Errorf("consumer ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if previous, ok := s.checkpoints[checkpoint.ConsumerID]; ok && checkpoint.Sequence < previous.Sequence {
		return fmt.Errorf("checkpoint sequence cannot move backwards: current %d, requested %d", previous.Sequence, checkpoint.Sequence)
	}
	if checkpoint.UpdatedAt.IsZero() { checkpoint.UpdatedAt = time.Now() }
	next := make(map[string]ResourceRecoveryTaskEventCheckpoint, len(s.checkpoints)+1)
	for id, value := range s.checkpoints { next[id] = value }
	next[checkpoint.ConsumerID] = checkpoint
	ids := make([]string, 0, len(next))
	for id := range next { ids = append(ids, id) }
	sort.Strings(ids)
	ordered := make(map[string]ResourceRecoveryTaskEventCheckpoint, len(next))
	for _, id := range ids { ordered[id] = next[id] }
	data, err := json.MarshalIndent(resourceRecoveryCheckpointFile{Version:1, Checkpoints:ordered}, "", "  ")
	if err != nil { return fmt.Errorf("encode event checkpoints: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".event-checkpoints-*.tmp")
	if err != nil { return fmt.Errorf("create event checkpoint temporary file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return fmt.Errorf("secure event checkpoint temporary file: %w", err) }
	if _, err := tmp.Write(data); err != nil { _ = tmp.Close(); return fmt.Errorf("write event checkpoints: %w", err) }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return fmt.Errorf("sync event checkpoints: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close event checkpoints: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	if err := replaceRecoveryTaskStoreFile(tmpName, s.path); err != nil { return fmt.Errorf("install event checkpoints: %w", err) }
	if directory, err := os.Open(dir); err == nil { _ = directory.Sync(); _ = directory.Close() }
	s.checkpoints = next
	return nil
}

var (
	_ ResourceRecoveryTaskEventCheckpointStore = (*MemoryResourceRecoveryTaskEventCheckpointStore)(nil)
	_ ResourceRecoveryTaskEventCheckpointStore = (*FileResourceRecoveryTaskEventCheckpointStore)(nil)
)
