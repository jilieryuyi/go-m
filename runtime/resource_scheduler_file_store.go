package runtime

import (
	"errors"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const resourceRecoveryStoreFormatVersion = 1

type resourceRecoveryStoreFile struct {
	Version int `json:"version"`
	Records []ResourceRecoveryTaskRecord `json:"records"`
	Events []ResourceRecoveryTaskEvent `json:"events,omitempty"`
}

// FileResourceRecoveryTaskStore persists task snapshots in one JSON file.
// It is safe for concurrent use through one store instance. Multiple
// processes or independent instances must not write the same path concurrently.
type FileResourceRecoveryTaskStore struct {
	mu sync.RWMutex
	path string
	records map[string]ResourceRecoveryTaskRecord
	events []ResourceRecoveryTaskEvent
	dispatcher *ResourceRecoveryTaskEventDispatcher
}

// NewFileResourceRecoveryTaskStore opens or creates a file-backed task store.
// The parent directory is created when necessary. The data file is restricted
// to owner read/write permissions where the platform supports them.
func NewFileResourceRecoveryTaskStore(path string) (*FileResourceRecoveryTaskStore, error) {
	if path == "" { return nil, fmt.Errorf("recovery task store path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve recovery task store path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
		return nil, fmt.Errorf("create recovery task store directory: %w", err)
	}
	s := &FileResourceRecoveryTaskStore{path: absolute, records: make(map[string]ResourceRecoveryTaskRecord), dispatcher: NewResourceRecoveryTaskEventDispatcher()}
	if err := s.load(); err != nil { return nil, err }
	if err := os.Chmod(absolute, 0600); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("secure recovery task store file: %w", err)
	}
	return s, nil
}

func (s *FileResourceRecoveryTaskStore) load() error {
	backupPath := s.path + ".bak"
	if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) {
		if _, backupErr := os.Stat(backupPath); backupErr == nil {
			if restoreErr := os.Rename(backupPath, s.path); restoreErr != nil {
				return fmt.Errorf("restore recovery task store backup: %w", restoreErr)
			}
		}
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { return nil }
		return fmt.Errorf("read recovery task store: %w", err)
	}
	var snapshot resourceRecoveryStoreFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("decode recovery task store %q: %w", s.path, err)
	}
	if snapshot.Version != resourceRecoveryStoreFormatVersion {
		return fmt.Errorf("unsupported recovery task store version %d", snapshot.Version)
	}
	s.events = append([]ResourceRecoveryTaskEvent(nil), snapshot.Events...)
	for _, record := range snapshot.Records {
		if err := validateResourceRecoveryTaskRecord(record); err != nil {
			return fmt.Errorf("invalid recovery task record %q: %w", record.ID, err)
		}
		if _, exists := s.records[record.ID]; exists {
			return fmt.Errorf("duplicate recovery task ID %q", record.ID)
		}
		s.records[record.ID] = cloneResourceRecoveryTaskRecord(record)
	}
	// A backup may remain if the process stopped after installing the new
	// snapshot but before deleting the previous snapshot. Remove it only after
	// the primary snapshot has been fully decoded and validated.
	_ = os.Remove(backupPath)
	return nil
}

func validateResourceRecoveryTaskRecord(record ResourceRecoveryTaskRecord) error {
	if record.ID == "" || record.Pool == "" || record.Key == "" {
		return fmt.Errorf("task ID, pool, and key must not be empty")
	}
	if record.ID != recoveryTaskID(record.Pool, record.Key) {
		return fmt.Errorf("task ID does not match pool and key")
	}
	switch record.State {
	case ResourceRecoveryTaskPending, ResourceRecoveryTaskRunning,
		ResourceRecoveryTaskSucceeded, ResourceRecoveryTaskFailed, ResourceRecoveryTaskCanceled, ResourceRecoveryTaskTimedOut:
	default:
		return fmt.Errorf("unknown task state %q", record.State)
	}
	if record.Attempts < 0 { return fmt.Errorf("attempt count must not be negative") }
	seenDependencies := make(map[string]struct{}, len(record.DependsOn))
	for _, dependencyID := range record.DependsOn {
		if dependencyID == "" || dependencyID == record.ID { return fmt.Errorf("dependency ID must be non-empty and must not refer to the task itself") }
		if _, exists := seenDependencies[dependencyID]; exists { return fmt.Errorf("duplicate dependency ID %q", dependencyID) }
		seenDependencies[dependencyID] = struct{}{}
	}
	return nil
}

func (s *FileResourceRecoveryTaskStore) Save(ctx context.Context, record ResourceRecoveryTaskRecord) error {
	if s == nil { return fmt.Errorf("nil file recovery task store") }
	if ctx == nil { return fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskRecord(record); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	previous, exists := s.records[record.ID]
	from := ResourceRecoveryTaskState("")
	if exists { from = previous.State }
	if err := validateResourceRecoveryTaskTransition(from, record.State); err != nil { return err }
	next := make(map[string]ResourceRecoveryTaskRecord, len(s.records)+1)
	for id, existing := range s.records { next[id] = cloneResourceRecoveryTaskRecord(existing) }
	next[record.ID] = cloneResourceRecoveryTaskRecord(record)
	events := append([]ResourceRecoveryTaskEvent(nil), s.events...)
	var emitted *ResourceRecoveryTaskEvent
	if !exists || from != record.State {
		event := ResourceRecoveryTaskEvent{Sequence:uint64(len(events)+1), TaskID:record.ID, Pool:record.Pool, Key:record.Key, From:from, To:record.State, Attempt:record.Attempts, Error:record.LastError, At:time.Now()}
		events = append(events, event)
		emitted = &event
	}
	if err := s.writeSnapshot(ctx, next, events); err != nil { return err }
	s.records = next
	s.events = events
	if emitted != nil && s.dispatcher != nil { s.dispatcher.Publish(*emitted) }
	return nil
}


func replaceRecoveryTaskStoreFile(tempPath, targetPath string) error {
	if err := os.Rename(tempPath, targetPath); err == nil { return nil } else {
		// Some platforms do not allow Rename to replace an existing file.
		// Preserve the old snapshot as a recoverable backup while installing
		// the new one; load() restores it if the process stops mid-replacement.
		if _, statErr := os.Stat(targetPath); statErr != nil { return err }
		backupPath := targetPath + ".bak"
		if removeErr := os.Remove(backupPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("remove stale recovery store backup: %w", removeErr)
		}
		if backupErr := os.Rename(targetPath, backupPath); backupErr != nil {
			return fmt.Errorf("move previous recovery store to backup: %w", backupErr)
		}
		if installErr := os.Rename(tempPath, targetPath); installErr != nil {
			restoreErr := os.Rename(backupPath, targetPath)
			if restoreErr != nil {
				return fmt.Errorf("install new recovery store: %v; restore previous store: %w", installErr, restoreErr)
			}
			return installErr
		}
		_ = os.Remove(backupPath)
		return nil
	}
}

func (s *FileResourceRecoveryTaskStore) writeSnapshot(ctx context.Context, records map[string]ResourceRecoveryTaskRecord, events []ResourceRecoveryTaskEvent) error {
	items := make([]ResourceRecoveryTaskRecord, 0, len(records))
	for _, record := range records { items = append(items, cloneResourceRecoveryTaskRecord(record)) }
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	data, err := json.MarshalIndent(resourceRecoveryStoreFile{
		Version: resourceRecoveryStoreFormatVersion, Records: items, Events: append([]ResourceRecoveryTaskEvent(nil), events...),
	}, "", "  ")
	if err != nil { return fmt.Errorf("encode recovery task store: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".resource-recovery-*.tmp")
	if err != nil { return fmt.Errorf("create recovery task store temporary file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return fmt.Errorf("secure recovery task store temporary file: %w", err) }
	if _, err := tmp.Write(data); err != nil { _ = tmp.Close(); return fmt.Errorf("write recovery task store: %w", err) }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return fmt.Errorf("sync recovery task store: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close recovery task store: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	if err := replaceRecoveryTaskStoreFile(tmpName, s.path); err != nil {
		return fmt.Errorf("replace recovery task store: %w", err)
	}
	// Directory sync is best-effort because some supported platforms do not
	// permit syncing directory handles. The file itself has already been synced
	// before the atomic rename.
	if directory, err := os.Open(dir); err == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}

// Delete removes one task record and atomically persists the resulting
// snapshot. Deleting a missing ID is an idempotent no-op.
func (s *FileResourceRecoveryTaskStore) Delete(ctx context.Context, id string) error {
	if s == nil { return fmt.Errorf("nil file recovery task store") }
	if ctx == nil { return fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if _, exists := s.records[id]; !exists { return nil }
	next := make(map[string]ResourceRecoveryTaskRecord, len(s.records)-1)
	for key, record := range s.records {
		if key != id { next[key] = cloneResourceRecoveryTaskRecord(record) }
	}
	if err := s.writeSnapshot(ctx, next, s.events); err != nil {
		return fmt.Errorf("persist recovery task deletion: %w", err)
	}
	s.records = next
	return nil
}

func (s *FileResourceRecoveryTaskStore) SubscribeTaskEvents(filter ResourceRecoveryTaskEventFilter, buffer int) (*ResourceRecoveryTaskEventSubscription, error) {
	if s == nil { return nil, fmt.Errorf("nil file recovery task store") }
	return s.dispatcher.Subscribe(filter, buffer)
}

func (s *FileResourceRecoveryTaskStore) ListEvents(ctx context.Context, taskID string) ([]ResourceRecoveryTaskEvent, error) {
	if s == nil { return nil, fmt.Errorf("nil file recovery task store") }
	if ctx == nil { return nil, fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return nil, err }
	s.mu.RLock()
	events := make([]ResourceRecoveryTaskEvent, 0, len(s.events))
	for _, event := range s.events { if taskID == "" || event.TaskID == taskID { events = append(events, event) } }
	s.mu.RUnlock()
	return events, nil
}

func (s *FileResourceRecoveryTaskStore) Get(ctx context.Context, id string) (ResourceRecoveryTaskRecord, bool, error) {
	if s == nil { return ResourceRecoveryTaskRecord{}, false, fmt.Errorf("nil file recovery task store") }
	if ctx == nil { return ResourceRecoveryTaskRecord{}, false, fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskRecord{}, false, err }
	s.mu.RLock()
	record, ok := s.records[id]
	s.mu.RUnlock()
	return cloneResourceRecoveryTaskRecord(record), ok, nil
}

func (s *FileResourceRecoveryTaskStore) List(ctx context.Context) ([]ResourceRecoveryTaskRecord, error) {
	if s == nil { return nil, fmt.Errorf("nil file recovery task store") }
	if ctx == nil { return nil, fmt.Errorf("nil recovery task store context") }
	if err := ctx.Err(); err != nil { return nil, err }
	s.mu.RLock()
	records := make([]ResourceRecoveryTaskRecord, 0, len(s.records))
	for _, record := range s.records { records = append(records, cloneResourceRecoveryTaskRecord(record)) }
	s.mu.RUnlock()
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records, nil
}

// Path returns the absolute backing-file path.
func (s *FileResourceRecoveryTaskStore) Path() string {
	if s == nil { return "" }
	return s.path
}

// Compile-time conformance checks for the built-in stores.
var (
	_ ResourceRecoveryTaskStore = (*MemoryResourceRecoveryTaskStore)(nil)
	_ ResourceRecoveryTaskStore = (*FileResourceRecoveryTaskStore)(nil)
	_ ResourceRecoveryTaskDeleter = (*MemoryResourceRecoveryTaskStore)(nil)
	_ ResourceRecoveryTaskDeleter = (*FileResourceRecoveryTaskStore)(nil)
	_ ResourceRecoveryTaskEventStore = (*MemoryResourceRecoveryTaskStore)(nil)
	_ ResourceRecoveryTaskEventStore = (*FileResourceRecoveryTaskStore)(nil)
)

