package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// JoinOrderAccuracyStore persists versioned tracker snapshots. Implementations
// must treat snapshots as immutable values and may retain their own copies.
type JoinOrderAccuracyStore interface {
	Load() (JoinOrderAccuracySnapshot, error)
	Save(JoinOrderAccuracySnapshot) error
}

// FileJoinOrderAccuracyStore stores snapshots as JSON using an atomic
// same-directory replacement. It uses only the Go standard library.
type FileJoinOrderAccuracyStore struct {
	Path string
	mu sync.Mutex
}

const maxJoinAccuracySnapshotBytes = 64 << 20

func (store *FileJoinOrderAccuracyStore) Save(snapshot JoinOrderAccuracySnapshot) error {
	if store == nil || store.Path == "" {
		return fmt.Errorf("Join accuracy file store requires a path")
	}
	if _, err := RestoreJoinOrderAccuracyTracker(snapshot); err != nil {
		return fmt.Errorf("refusing invalid Join accuracy snapshot: %w", err)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode Join accuracy snapshot: %w", err)
	}
	if len(data) > maxJoinAccuracySnapshotBytes {
		return fmt.Errorf("Join accuracy snapshot exceeds %d bytes", maxJoinAccuracySnapshotBytes)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	dir := filepath.Dir(store.Path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create Join accuracy snapshot directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".join-accuracy-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary Join accuracy snapshot: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return fmt.Errorf("set Join accuracy snapshot permissions: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write Join accuracy snapshot: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync Join accuracy snapshot: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close Join accuracy snapshot: %w", err)
	}
	if err := os.Rename(tempPath, store.Path); err != nil {
		return fmt.Errorf("replace Join accuracy snapshot: %w", err)
	}
	if directory, err := os.Open(dir); err == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}

func (store *FileJoinOrderAccuracyStore) Load() (JoinOrderAccuracySnapshot, error) {
	if store == nil || store.Path == "" {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy file store requires a path")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	file, err := os.Open(store.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return JoinOrderAccuracySnapshot{}, fmt.Errorf("%w: %s", ErrJoinOrderAccuracySnapshotNotFound, store.Path)
		}
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("open Join accuracy snapshot: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("stat Join accuracy snapshot: %w", err)
	}
	if info.Size() > maxJoinAccuracySnapshotBytes {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy snapshot exceeds %d bytes", maxJoinAccuracySnapshotBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxJoinAccuracySnapshotBytes+1))
	if err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("read Join accuracy snapshot: %w", err)
	}
	if len(data) > maxJoinAccuracySnapshotBytes {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy snapshot exceeds %d bytes", maxJoinAccuracySnapshotBytes)
	}
	var snapshot JoinOrderAccuracySnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("decode Join accuracy snapshot: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy snapshot contains trailing JSON data")
	}
	if _, err := RestoreJoinOrderAccuracyTracker(snapshot); err != nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("validate Join accuracy snapshot: %w", err)
	}
	return snapshot, nil
}

// SaveJoinOrderAccuracyTracker exports and persists a consistent tracker state.
func SaveJoinOrderAccuracyTracker(store JoinOrderAccuracyStore, tracker *JoinOrderAccuracyTracker) error {
	if store == nil {
		return fmt.Errorf("Join accuracy store is nil")
	}
	snapshot, err := tracker.Export()
	if err != nil {
		return err
	}
	return store.Save(snapshot)
}

// LoadJoinOrderAccuracyTracker loads and validates a persisted tracker state.
func LoadJoinOrderAccuracyTracker(store JoinOrderAccuracyStore) (*JoinOrderAccuracyTracker, error) {
	if store == nil {
		return nil, fmt.Errorf("Join accuracy store is nil")
	}
	snapshot, err := store.Load()
	if err != nil {
		return nil, err
	}
	return RestoreJoinOrderAccuracyTracker(snapshot)
}
