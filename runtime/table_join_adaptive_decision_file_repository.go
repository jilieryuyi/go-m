package runtime

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
)

const maxJoinAdaptiveDecisionRecordBytes = 16 << 20

// FileJoinAdaptiveDecisionRepository stores one JSON decision per line. Each
// append is synced before it becomes visible through the in-memory index.
// Use one repository instance per file within a process.
type FileJoinAdaptiveDecisionRepository struct {
	mu sync.Mutex
	path string
	loaded bool
	store *JoinAdaptiveDecisionStore
}

// NewFileJoinAdaptiveDecisionRepository opens or creates an append-only
// decision journal and validates all existing records before returning.
func NewFileJoinAdaptiveDecisionRepository(path string) (*FileJoinAdaptiveDecisionRepository, error) {
	if path == "" {
		return nil, fmt.Errorf("Join adaptive decision file path is empty")
	}
	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	repository.mu.Lock()
	err := repository.loadLocked()
	repository.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return repository, nil
}

func (repository *FileJoinAdaptiveDecisionRepository) loadLocked() error {
	if repository.loaded {
		return nil
	}
	store := &JoinAdaptiveDecisionStore{}
	file, err := os.Open(repository.path)
	if err != nil {
		if os.IsNotExist(err) {
			repository.store = store
			repository.loaded = true
			return nil
		}
		return fmt.Errorf("open Join adaptive decision file: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), maxJoinAdaptiveDecisionRecordBytes)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		var record JoinAdaptiveDecisionRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			return fmt.Errorf("decode Join adaptive decision file line %d: %w", lineNumber, err)
		}
		if err := store.Append(record); err != nil {
			return fmt.Errorf("validate Join adaptive decision file line %d: %w", lineNumber, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read Join adaptive decision file: %w", err)
	}
	repository.store = store
	repository.loaded = true
	return nil
}

func cloneJoinAdaptiveDecisionStore(source *JoinAdaptiveDecisionStore) *JoinAdaptiveDecisionStore {
	clone := &JoinAdaptiveDecisionStore{byWorkload: make(map[string][]JoinAdaptiveDecisionRecord)}
	if source == nil {
		return clone
	}
	source.mu.RLock()
	for workloadID, history := range source.byWorkload {
		clone.byWorkload[workloadID] = append([]JoinAdaptiveDecisionRecord(nil), history...)
	}
	source.mu.RUnlock()
	return clone
}

// Append validates against a detached index, appends and fsyncs the JSONL
// record, then publishes the new index. A failed write attempts to truncate
// back to the original file length so a partial record is not replayed.
func (repository *FileJoinAdaptiveDecisionRepository) Append(record JoinAdaptiveDecisionRecord) error {
	if repository == nil {
		return fmt.Errorf("Join adaptive decision file repository is nil")
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if err := repository.loadLocked(); err != nil {
		return err
	}
	if record.WorkloadID != "" && record.Sequence > 0 {
		existing, err := repository.store.Snapshot(record.WorkloadID)
		if err != nil {
			return err
		}
		for _, previous := range existing {
			if previous.Sequence == record.Sequence {
				if record == previous {
					return nil
				}
				return fmt.Errorf("Join adaptive decision sequence %d conflicts with file-backed history", record.Sequence)
			}
		}
	}
	nextStore := cloneJoinAdaptiveDecisionStore(repository.store)
	if err := nextStore.Append(record); err != nil {
		return err
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode Join adaptive decision: %w", err)
	}
	encoded = append(encoded, '\n')

	file, err := os.OpenFile(repository.path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open Join adaptive decision file for append: %w", err)
	}
	start, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		file.Close()
		return fmt.Errorf("seek Join adaptive decision file: %w", err)
	}
	n, writeErr := file.Write(encoded)
	if writeErr == nil && n != len(encoded) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if writeErr != nil {
		rollbackErr := file.Truncate(start)
		if rollbackErr == nil {
			rollbackErr = file.Sync()
		}
		closeErr := file.Close()
		if rollbackErr != nil {
			return fmt.Errorf("append Join adaptive decision: %v; rollback failed: %w", writeErr, rollbackErr)
		}
		if closeErr != nil {
			return fmt.Errorf("append Join adaptive decision: %v; close after rollback: %w", writeErr, closeErr)
		}
		return fmt.Errorf("append Join adaptive decision: %w", writeErr)
	}
	repository.store = nextStore
	if err := file.Close(); err != nil {
		return fmt.Errorf("close synced Join adaptive decision file: %w", err)
	}
	return nil
}

// Snapshot returns a detached, sequence-ordered history for one workload.
func (repository *FileJoinAdaptiveDecisionRepository) Snapshot(workloadID string) ([]JoinAdaptiveDecisionRecord, error) {
	if repository == nil || workloadID == "" {
		return nil, fmt.Errorf("Join adaptive decision file snapshot requires a repository and workload ID")
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if err := repository.loadLocked(); err != nil {
		return nil, err
	}
	return repository.store.Snapshot(workloadID)
}
