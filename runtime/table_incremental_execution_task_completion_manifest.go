package runtime

import (
	"fmt"
	"errors"
	"sort"
	"sync"
	"time"
)

var ErrTableIncrementalTaskCompletionManifestNotFound = errors.New("task completion manifest not found")

// TableIncrementalTaskCompletionManifest declares the complete set of
// committed operation keys that make one scheduler task eligible for success.
type TableIncrementalTaskCompletionManifest struct {
	RunID string
	PlanNodeID string
	OperationKeys []string
	CompletedAt time.Time
}

type TableIncrementalTaskCompletionManifestStore interface {
	LoadTaskCompletionManifest(runID, planNodeID string) (TableIncrementalTaskCompletionManifest, error)
}

type MemoryTableIncrementalTaskCompletionManifestStore struct {
	mu sync.RWMutex
	manifests map[string]TableIncrementalTaskCompletionManifest
}

func NewMemoryTableIncrementalTaskCompletionManifestStore() *MemoryTableIncrementalTaskCompletionManifestStore {
	return &MemoryTableIncrementalTaskCompletionManifestStore{manifests: make(map[string]TableIncrementalTaskCompletionManifest)}
}

func taskCompletionManifestKey(runID, planNodeID string) string { return runID + "\x00" + planNodeID }

func (s *MemoryTableIncrementalTaskCompletionManifestStore) PutTaskCompletionManifest(manifest TableIncrementalTaskCompletionManifest) error {
	if s == nil { return fmt.Errorf("task completion manifest store is nil") }
	if manifest.RunID == "" || manifest.PlanNodeID == "" || len(manifest.OperationKeys) == 0 { return fmt.Errorf("task completion manifest identity and operation keys are required") }
	keys := append([]string(nil), manifest.OperationKeys...)
	sort.Strings(keys)
	for i, key := range keys { if key == "" || (i > 0 && keys[i-1] == key) { return fmt.Errorf("task completion manifest contains an empty or duplicate operation key") } }
	manifest.OperationKeys = keys
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.manifests == nil { s.manifests = make(map[string]TableIncrementalTaskCompletionManifest) }
	key := taskCompletionManifestKey(manifest.RunID, manifest.PlanNodeID)
	if old, ok := s.manifests[key]; ok {
		if len(old.OperationKeys) != len(keys) { return fmt.Errorf("task completion manifest is immutable") }
		for i := range keys { if old.OperationKeys[i] != keys[i] { return fmt.Errorf("task completion manifest is immutable") } }
		return nil
	}
	s.manifests[key] = manifest
	return nil
}

func (s *MemoryTableIncrementalTaskCompletionManifestStore) LoadTaskCompletionManifest(runID, planNodeID string) (TableIncrementalTaskCompletionManifest, error) {
	if s == nil { return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("task completion manifest store is nil") }
	s.mu.RLock()
	defer s.mu.RUnlock()
	manifest, ok := s.manifests[taskCompletionManifestKey(runID, planNodeID)]
	if !ok { return TableIncrementalTaskCompletionManifest{}, fmt.Errorf("%w: run %q task %q", ErrTableIncrementalTaskCompletionManifestNotFound, runID, planNodeID) }
	manifest.OperationKeys = append([]string(nil), manifest.OperationKeys...)
	return manifest, nil
}
