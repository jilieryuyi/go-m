package runtime

import (
	"errors"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

const taskResultRunIndexVersion = 1

type taskResultRunIndexPayload struct {
	Version int `json:"version"`
	RunID string `json:"runId"`
	Keys []string `json:"keys"`
}

type taskResultRunIndexEnvelope struct {
	Payload json.RawMessage `json:"payload"`
	Checksum string `json:"checksum"`
}

func (s *FileTableIncrementalTaskResultStore) runIndexPath(runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(s.directory, "task-result-indexes", hex.EncodeToString(sum[:])+".json")
}

// writeRecordWithIndex publishes the run index before the record. A crash
// between these writes can leave a dangling index key, which readers detect
// and report; it cannot silently hide a durable record from run enumeration.
func (s *FileTableIncrementalTaskResultStore) writeRecordWithIndex(record TableIncrementalTaskExecutionResult) error {
	base := &TableIncrementalExecutionFileStore{directory: s.directory}
	unlock, err := base.acquireRunLock("task-result-index:" + record.RunID)
	if err != nil { return err }
	defer unlock()

	index, err := s.loadOrRebuildRunIndexLocked(record.RunID)
	if err != nil { return err }
	position := sort.SearchStrings(index.Keys, record.IdempotencyKey)
	if position == len(index.Keys) || index.Keys[position] != record.IdempotencyKey {
		index.Keys = append(index.Keys, "")
		copy(index.Keys[position+1:], index.Keys[position:])
		index.Keys[position] = record.IdempotencyKey
		if err := s.writeRunIndexLocked(index); err != nil { return err }
	}
	return s.writeRecord(record)
}

func (s *FileTableIncrementalTaskResultStore) loadOrRebuildRunIndexLocked(runID string) (taskResultRunIndexPayload, error) {
	path := s.runIndexPath(runID)
	data, err := os.ReadFile(path)
	if err == nil {
		index, decodeErr := decodeTaskResultRunIndex(data, runID)
		if decodeErr == nil { return index, nil }
		// Rebuild from the authoritative journal when an index is corrupt.
	} else if !errors.Is(err, os.ErrNotExist) {
		return taskResultRunIndexPayload{}, err
	}
	keys, err := s.scanTaskResultKeysForRunLocked(runID)
	if err != nil { return taskResultRunIndexPayload{}, err }
	index := taskResultRunIndexPayload{Version: taskResultRunIndexVersion, RunID: runID, Keys: keys}
	if err := s.writeRunIndexLocked(index); err != nil { return taskResultRunIndexPayload{}, err }
	return index, nil
}

func (s *FileTableIncrementalTaskResultStore) scanTaskResultKeysForRunLocked(runID string) ([]string, error) {
	directory := filepath.Join(s.directory, "task-results")
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) { return []string{}, nil }
	if err != nil { return nil, err }
	keys := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" { continue }
		info, err := entry.Info()
		if err != nil { return nil, err }
		if !info.Mode().IsRegular() { continue }
		if info.Size() < 0 || info.Size() > 16*1024*1024 { return nil, fmt.Errorf("task result record %q exceeds size limit", entry.Name()) }
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil { return nil, err }
		var envelope taskResultFileEnvelope
		if err := json.Unmarshal(data, &envelope); err != nil { return nil, fmt.Errorf("decode task result record %q: %w", entry.Name(), err) }
		var identity struct { IdempotencyKey string `json:"idempotencyKey"` }
		if err := json.Unmarshal(envelope.Payload, &identity); err != nil { return nil, fmt.Errorf("decode task result identity %q: %w", entry.Name(), err) }
		record, err := decodeTaskResultRecord(data, identity.IdempotencyKey)
		if err != nil { return nil, fmt.Errorf("validate task result record %q: %w", entry.Name(), err) }
		sum := sha256.Sum256([]byte(record.IdempotencyKey))
		if entry.Name() != hex.EncodeToString(sum[:])+".json" { return nil, fmt.Errorf("task result record %q has an unexpected filename", entry.Name()) }
		if record.RunID == runID { keys = append(keys, record.IdempotencyKey) }
	}
	sort.Strings(keys)
	return keys, nil
}

func (s *FileTableIncrementalTaskResultStore) writeRunIndexLocked(index taskResultRunIndexPayload) error {
	payload, err := json.Marshal(index)
	if err != nil { return err }
	sum := sha256.Sum256(payload)
	data, err := json.Marshal(taskResultRunIndexEnvelope{Payload: payload, Checksum: hex.EncodeToString(sum[:])})
	if err != nil { return err }
	directory := filepath.Dir(s.runIndexPath(index.RunID))
	if err := os.MkdirAll(directory, 0700); err != nil { return err }
	file, err := os.CreateTemp(directory, ".run-index-*.tmp")
	if err != nil { return err }
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(0600); err != nil { file.Close(); return err }
	if _, err := file.Write(data); err != nil { file.Close(); return err }
	if err := file.Sync(); err != nil { file.Close(); return err }
	if err := file.Close(); err != nil { return err }
	if err := os.Rename(temp, s.runIndexPath(index.RunID)); err != nil { return err }
	return syncDirectory(directory)
}

func decodeTaskResultRunIndex(data []byte, runID string) (taskResultRunIndexPayload, error) {
	var envelope taskResultRunIndexEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil { return taskResultRunIndexPayload{}, err }
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) { return taskResultRunIndexPayload{}, fmt.Errorf("task result run index checksum mismatch") }
	var index taskResultRunIndexPayload
	if err := json.Unmarshal(envelope.Payload, &index); err != nil { return index, err }
	if index.Version != taskResultRunIndexVersion || index.RunID != runID { return index, fmt.Errorf("task result run index identity or version mismatch") }
	for i, key := range index.Keys {
		if key == "" || (i > 0 && index.Keys[i-1] >= key) { return index, fmt.Errorf("task result run index keys are not strictly ordered") }
	}
	return index, nil
}

// RebuildRunIndex explicitly reconstructs one run's derived index from the
// authoritative task-result files. It is useful after an interrupted
// index-first publication leaves a dangling key. Corrupt journal records still
// abort the rebuild; this operation never edits or deletes journal records.
func (s *FileTableIncrementalTaskResultStore) RebuildRunIndex(runID string) error {
	if s == nil { return fmt.Errorf("task result store is nil") }
	if runID == "" { return fmt.Errorf("run ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	base := &TableIncrementalExecutionFileStore{directory: s.directory}
	unlock, err := base.acquireRunLock("task-result-index:" + runID)
	if err != nil { return err }
	defer unlock()
	keys, err := s.scanTaskResultKeysForRunLocked(runID)
	if err != nil { return err }
	return s.writeRunIndexLocked(taskResultRunIndexPayload{Version: taskResultRunIndexVersion, RunID: runID, Keys: keys})
}

// TableIncrementalTaskResultRunIndexAudit reports consistency between a
// persisted run index and the authoritative result journal.
type TableIncrementalTaskResultRunIndexAudit struct {
	RunID string
	IndexedRecords int
	AuthoritativeRecords int
	MissingKeys []string
	StaleKeys []string
	Consistent bool
}

// AuditRunIndex compares the sidecar with the authoritative journal without
// modifying either. It deliberately performs a full journal scan and should
// be used for diagnostics/maintenance, not on the steady-state read path.
func (s *FileTableIncrementalTaskResultStore) AuditRunIndex(runID string) (TableIncrementalTaskResultRunIndexAudit, error) {
	audit := TableIncrementalTaskResultRunIndexAudit{RunID: runID}
	if s == nil { return audit, fmt.Errorf("task result store is nil") }
	if runID == "" { return audit, fmt.Errorf("run ID must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	base := &TableIncrementalExecutionFileStore{directory: s.directory}
	unlock, err := base.acquireRunLock("task-result-index:" + runID)
	if err != nil { return audit, err }
	defer unlock()
	indexData, err := os.ReadFile(s.runIndexPath(runID))
	if err != nil { return audit, err }
	index, err := decodeTaskResultRunIndex(indexData, runID)
	if err != nil { return audit, err }
	authoritative, err := s.scanTaskResultKeysForRunLocked(runID)
	if err != nil { return audit, err }
	indexedSet := make(map[string]struct{}, len(index.Keys))
	authoritativeSet := make(map[string]struct{}, len(authoritative))
	for _, key := range index.Keys { indexedSet[key] = struct{}{} }
	for _, key := range authoritative { authoritativeSet[key] = struct{}{} }
	for _, key := range authoritative {
		if _, ok := indexedSet[key]; !ok { audit.MissingKeys = append(audit.MissingKeys, key) }
	}
	for _, key := range index.Keys {
		if _, ok := authoritativeSet[key]; !ok { audit.StaleKeys = append(audit.StaleKeys, key) }
	}
	audit.IndexedRecords = len(index.Keys)
	audit.AuthoritativeRecords = len(authoritative)
	audit.Consistent = len(audit.MissingKeys) == 0 && len(audit.StaleKeys) == 0
	return audit, nil
}

// listByRunIndexed reads only the keys recorded for one run, instead of
// enumerating every journal file. The run lock serializes it with index-first
// writers across cooperating processes.
func (s *FileTableIncrementalTaskResultStore) listByRunIndexed(runID string) ([]TableIncrementalTaskExecutionResult, error) {
	base := &TableIncrementalExecutionFileStore{directory: s.directory}
	unlock, err := base.acquireRunLock("task-result-index:" + runID)
	if err != nil { return nil, err }
	defer unlock()
	index, err := s.loadOrRebuildRunIndexLocked(runID)
	if err != nil { return nil, err }
	results := make([]TableIncrementalTaskExecutionResult, 0, len(index.Keys))
	for _, key := range index.Keys {
		data, err := os.ReadFile(s.recordPath(key))
		if err != nil { return nil, fmt.Errorf("read indexed task result %q: %w", key, err) }
		record, err := decodeTaskResultRecord(data, key)
		if err != nil { return nil, fmt.Errorf("validate indexed task result %q: %w", key, err) }
		if record.RunID != runID { return nil, fmt.Errorf("indexed task result %q belongs to another run", key) }
		results = append(results, cloneTaskExecutionResult(record))
	}
	return results, nil
}
