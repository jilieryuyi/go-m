package runtime

import (
	"bytes"
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	maxJoinAdaptiveDecisionRecordBytes = 16 << 20
	maxJoinAdaptiveDecisionBatchRecords = 256
	maxJoinAdaptiveDecisionBatchBytes = 16 << 20
)

// FileJoinAdaptiveDecisionRepository stores one JSON decision per line. Each
// append is synced before it becomes visible through the in-memory index.
// Operations coordinate through the shared WAL writer-lifecycle gate on Linux; on other platforms, cross-instance coordination is not guaranteed.
type FileJoinAdaptiveDecisionRepository struct {
	mu sync.Mutex
	// acquireGate is an internal seam for deterministic coordination-failure tests.
	// Production repositories use the platform lifecycle gate when it is nil.
	acquireGate func(string) (func() error, error)
	appendJournalBytes func(joinAdaptiveDecisionAppendFile, []byte) (os.FileInfo, error)
	recoverySyncFile func(*os.File) error
	recoverySyncDir func(string) error
	recoveryWrite func(*os.File, []byte) (int, error)
	recoveryTruncate func(*os.File, int64) error
	recoveryBeforeMutation func(*os.File) error
	compactionHooks joinAdaptiveDecisionCompactionHooks
	path string
	loaded bool
	loadedFileInfo os.FileInfo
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
	releaseGate, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(filepath.Dir(path))
	if err != nil {
		repository.mu.Unlock()
		return nil, fmt.Errorf("acquire Join adaptive decision file gate during open: %w", err)
	}
	err = repository.loadLocked()
	releaseErr := releaseGate()
	repository.mu.Unlock()
	if err != nil {
		return nil, errors.Join(err, releaseErr)
	}
	if releaseErr != nil {
		return nil, fmt.Errorf("release Join adaptive decision file gate after open: %w", releaseErr)
	}
	return repository, nil
}

// verifyJoinAdaptiveDecisionJournalFile rejects symlinks and non-regular files
// after opening a journal path. Comparing the opened descriptor with Lstat's
// result also detects a path replacement that happened between open and check.
func verifyJoinAdaptiveDecisionJournalFile(path string, file *os.File) (os.FileInfo, error) {
	openedInfo, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat opened Join adaptive decision journal: %w", err)
	}
	if !openedInfo.Mode().IsRegular() {
		return nil, fmt.Errorf("Join adaptive decision journal must be a regular file")
	}
	pathInfo, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect Join adaptive decision journal path: %w", err)
	}
	if pathInfo.Mode()&os.ModeSymlink != 0 || !pathInfo.Mode().IsRegular() {
		return nil, fmt.Errorf("Join adaptive decision journal path must be a regular non-symlink file")
	}
	if !os.SameFile(openedInfo, pathInfo) {
		return nil, fmt.Errorf("Join adaptive decision journal path changed while opening")
	}
	return openedInfo, nil
}

func (repository *FileJoinAdaptiveDecisionRepository) loadLocked() error {
	if repository.loaded {
		return nil
	}
	store := &JoinAdaptiveDecisionStore{}
	file, err := openJoinAdaptiveDecisionJournalFile(repository.path, os.O_RDONLY, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			repository.store = store
			repository.loadedFileInfo = nil
			repository.loaded = true
			return nil
		}
		return fmt.Errorf("open Join adaptive decision file: %w", err)
	}
	defer file.Close()
	info, err := verifyJoinAdaptiveDecisionJournalFile(repository.path, file)
	if err != nil {
		return err
	}
	if info.Size() > 0 {
		var lastByte [1]byte
		if _, err := file.ReadAt(lastByte[:], info.Size()-1); err != nil {
			return fmt.Errorf("inspect Join adaptive decision file terminator: %w", err)
		}
		if lastByte[0] != '\n' {
			return fmt.Errorf("Join adaptive decision file has an unterminated final JSONL record")
		}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind Join adaptive decision file: %w", err)
	}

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
	repository.loadedFileInfo = info
	repository.loaded = true
	return nil
}

// markLoadedFileCurrentLocked refreshes the metadata snapshot after a
// successful mutation. FileInfo values are snapshots, not live handles: if
// they are left at the pre-append size, the next operation treats our own
// append as an external change and replays the entire JSONL journal.
func (repository *FileJoinAdaptiveDecisionRepository) invalidateLoadedMetadataLocked() {
	repository.loaded = false
	repository.store = nil
	repository.loadedFileInfo = nil
}


// verifyJoinAdaptiveDecisionPathIdentity confirms that the journal path still
// names the inode whose append has just been synced. This closes the
// open/verify-to-write replacement window for callers that publish an append
// only after the descriptor write completes.
func verifyJoinAdaptiveDecisionPathIdentity(path string, openedInfo os.FileInfo) error {
	if openedInfo == nil {
		return fmt.Errorf("Join adaptive decision append returned no opened-file identity")
	}
	pathInfo, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect Join adaptive decision path after append: %w", err)
	}
	if pathInfo.Mode()&os.ModeSymlink != 0 || !pathInfo.Mode().IsRegular() || !os.SameFile(openedInfo, pathInfo) {
		return fmt.Errorf("Join adaptive decision journal path changed during append; synced bytes may belong to a detached file")
	}
	return nil
}

// markLoadedFileCurrentFromInfoLocked records metadata from the descriptor
// used for the durable append, avoiding a second open/stat cycle. Lstat still
// verifies that the path names that same regular, non-symlink file.
func (repository *FileJoinAdaptiveDecisionRepository) markLoadedFileCurrentFromInfoLocked(openedInfo os.FileInfo) {
	if openedInfo == nil {
		repository.invalidateLoadedMetadataLocked()
		return
	}
	pathInfo, err := os.Lstat(repository.path)
	if err != nil || pathInfo.Mode()&os.ModeSymlink != 0 || !pathInfo.Mode().IsRegular() || !os.SameFile(openedInfo, pathInfo) {
		repository.invalidateLoadedMetadataLocked()
		return
	}
	repository.loadedFileInfo = openedInfo
	repository.loaded = true
}

func (repository *FileJoinAdaptiveDecisionRepository) markLoadedFileCurrentLocked() {
	file, err := openJoinAdaptiveDecisionJournalFile(repository.path, os.O_RDONLY, 0)
	if err != nil {
		repository.invalidateLoadedMetadataLocked()
		return
	}
	info, verifyErr := verifyJoinAdaptiveDecisionJournalFile(repository.path, file)
	closeErr := file.Close()
	if verifyErr != nil || closeErr != nil {
		repository.invalidateLoadedMetadataLocked()
		return
	}
	repository.loadedFileInfo = info
	repository.loaded = true
}

// refreshIfChangedLocked reuses the in-memory index while the journal's file
// identity, size, and modification time remain unchanged. The caller must
// hold the shared lifecycle gate as well as repository.mu.
func (repository *FileJoinAdaptiveDecisionRepository) refreshIfChangedLocked() error {
	if !repository.loaded {
		return repository.loadLocked()
	}
	info, err := os.Stat(repository.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && repository.loadedFileInfo == nil {
			return nil
		}
		if errors.Is(err, os.ErrNotExist) {
			repository.loaded = false
			repository.store = nil
			repository.loadedFileInfo = nil
			return repository.loadLocked()
		}
		return fmt.Errorf("stat Join adaptive decision file before refresh: %w", err)
	}
	if repository.loadedFileInfo != nil &&
		os.SameFile(repository.loadedFileInfo, info) &&
		repository.loadedFileInfo.Size() == info.Size() &&
		repository.loadedFileInfo.ModTime().Equal(info.ModTime()) {
		return nil
	}
	repository.loaded = false
	repository.store = nil
	repository.loadedFileInfo = nil
	return repository.loadLocked()
}

// refreshAfterRecoveryLocked discards any cached view and reloads the journal
// while the caller holds the repository mutex and shared writer gate.
func (repository *FileJoinAdaptiveDecisionRepository) refreshAfterRecoveryLocked() error {
	repository.loaded = false
	repository.store = nil
	if err := repository.loadLocked(); err != nil {
		return fmt.Errorf("refresh Join adaptive decision journal after recovery: %w", err)
	}
	return nil
}

// RecoverInterruptedAppend repairs only the final unterminated JSONL record.
// A complete valid tail is terminated; an invalid partial tail is discarded.
// The validated prefix must be sound before any mutation is made.
const joinAdaptiveDecisionRecoveryScanChunkBytes = 64 * 1024

// findJoinAdaptiveDecisionLastNewline scans backwards in bounded chunks. It
// returns -1 when the file contains no newline and never allocates in
// proportion to the journal's total size.
func findJoinAdaptiveDecisionLastNewline(file *os.File, size int64) (int64, error) {
	var chunk [joinAdaptiveDecisionRecoveryScanChunkBytes]byte
	for end := size; end > 0; {
		start := end - int64(len(chunk))
		if start < 0 {
			start = 0
		}
		n := int(end - start)
		if _, err := file.ReadAt(chunk[:n], start); err != nil {
			return -1, fmt.Errorf("read Join adaptive decision recovery scan chunk: %w", err)
		}
		if offset := bytes.LastIndexByte(chunk[:n], '\n'); offset >= 0 {
			return start + int64(offset), nil
		}
		end = start
	}
	return -1, nil
}

func (repository *FileJoinAdaptiveDecisionRepository) RecoverInterruptedAppend() (repaired bool, retErr error) {
	if repository == nil {
		return false, fmt.Errorf("Join adaptive decision file repository is nil")
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	acquireGate := repository.acquireGate
	if acquireGate == nil {
		acquireGate = acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1
	}
	release, err := acquireGate(filepath.Dir(repository.path))
	if err != nil {
		return false, fmt.Errorf("acquire Join adaptive decision recovery gate: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, release()) }()

	info, err := os.Lstat(repository.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if err := repository.refreshAfterRecoveryLocked(); err != nil {
				return false, err
			}
			return false, nil
		}
		return false, fmt.Errorf("stat Join adaptive decision journal for recovery: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("Join adaptive decision recovery requires a regular non-symlink file")
	}
	file, err := openJoinAdaptiveDecisionJournalFile(repository.path, os.O_RDWR, 0600)
	if err != nil {
		return false, fmt.Errorf("open Join adaptive decision journal for recovery: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, file.Close()) }()
	openedInfo, err := file.Stat()
	if err != nil || !os.SameFile(info, openedInfo) {
		if err != nil {
			return false, fmt.Errorf("verify opened Join adaptive decision journal: %w", err)
		}
		return false, fmt.Errorf("Join adaptive decision journal path changed during recovery")
	}
	info, err = file.Stat()
	if err != nil {
		return false, fmt.Errorf("stat opened Join adaptive decision journal: %w", err)
	}
	originalSize := info.Size()
	if originalSize == 0 {
		if err := repository.refreshAfterRecoveryLocked(); err != nil {
			return false, err
		}
		return false, nil
	}
	var lastByte [1]byte
	if _, err := file.ReadAt(lastByte[:], originalSize-1); err != nil {
		return false, fmt.Errorf("inspect Join adaptive decision recovery terminator: %w", err)
	}
	if lastByte[0] == '\n' {
		// A previous recovery process may have written/truncated the tail and
		// then exited before completing its durability barriers. A terminated
		// journal is structurally valid, but a retry must still repeat Sync
		// and directory Sync before treating recovery as complete.
		syncFile := repository.recoverySyncFile
		if syncFile == nil {
			syncFile = func(file *os.File) error { return file.Sync() }
		}
		if err := syncFile(file); err != nil {
			return false, fmt.Errorf("sync already-terminated Join adaptive decision journal: %w", err)
		}
		syncDir := repository.recoverySyncDir
		if syncDir == nil {
			syncDir = syncResourceRecoveryTaskConsumerWALDirectoryV1
		}
		if err := syncDir(filepath.Dir(repository.path)); err != nil {
			return false, fmt.Errorf("sync already-terminated Join adaptive decision directory: %w", err)
		}
		if err := repository.refreshAfterRecoveryLocked(); err != nil {
			return false, err
		}
		return false, nil
	}

	lastNewline, err := findJoinAdaptiveDecisionLastNewline(file, originalSize)
	if err != nil {
		return false, err
	}
	prefixSize := lastNewline + 1
	tailSize := originalSize - prefixSize
	if tailSize <= 0 || tailSize > maxJoinAdaptiveDecisionRecordBytes {
		return false, fmt.Errorf("unterminated Join adaptive decision tail size %d exceeds recovery limit %d", tailSize, maxJoinAdaptiveDecisionRecordBytes)
	}

	// Validate the committed prefix with the same per-record bound as normal
	// loading, without materializing the complete journal in memory.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, fmt.Errorf("rewind Join adaptive decision recovery prefix: %w", err)
	}
	store := &JoinAdaptiveDecisionStore{}
	scanner := bufio.NewScanner(io.LimitReader(file, prefixSize))
	scanner.Buffer(make([]byte, 64*1024), maxJoinAdaptiveDecisionRecordBytes)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		var record JoinAdaptiveDecisionRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			return false, fmt.Errorf("validate recovery prefix line %d: %w", lineNumber, err)
		}
		if err := store.Append(record); err != nil {
			return false, fmt.Errorf("validate recovery prefix line %d: %w", lineNumber, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("scan recovery prefix: %w", err)
	}

	tail := make([]byte, int(tailSize))
	if _, err := file.ReadAt(tail, prefixSize); err != nil {
		return false, fmt.Errorf("read bounded Join adaptive decision recovery tail: %w", err)
	}
	var complete JoinAdaptiveDecisionRecord
	if err := json.Unmarshal(tail, &complete); err == nil {
		if err := store.Append(complete); err == nil {
			if _, err := file.Seek(0, io.SeekEnd); err != nil {
				return false, fmt.Errorf("seek recovered Join adaptive decision journal: %w", err)
			}
			if repository.recoveryBeforeMutation != nil {
				if err := repository.recoveryBeforeMutation(file); err != nil {
					return false, fmt.Errorf("prepare Join adaptive decision recovery mutation: %w", err)
				}
			}
			if err := verifyJoinAdaptiveDecisionPathIdentity(repository.path, openedInfo); err != nil {
				return false, err
			}
			write := repository.recoveryWrite
			if write == nil {
				write = func(file *os.File, data []byte) (int, error) { return file.Write(data) }
			}
			n, writeErr := write(file, []byte{'\n'})
			if n > 0 {
				repaired = true
			}
			if writeErr == nil && n != 1 {
				writeErr = io.ErrShortWrite
			}
			if writeErr != nil {
				truncate := repository.recoveryTruncate
				if truncate == nil {
					truncate = func(file *os.File, size int64) error { return file.Truncate(size) }
				}
				rollbackErr := truncate(file, originalSize)
				if rollbackErr == nil {
					rollbackErr = file.Sync()
				}
				repaired = rollbackErr != nil
				return repaired, fmt.Errorf("terminate recovered Join adaptive decision record: %w", errors.Join(writeErr, rollbackErr))
			}
			repaired = true
		} else {
			return false, fmt.Errorf("validate interrupted Join adaptive decision record: %w", err)
		}
	} else {
		if repository.recoveryBeforeMutation != nil {
			if err := repository.recoveryBeforeMutation(file); err != nil {
				return false, fmt.Errorf("prepare Join adaptive decision tail truncation: %w", err)
			}
		}
		if err := verifyJoinAdaptiveDecisionPathIdentity(repository.path, openedInfo); err != nil {
			return false, err
		}
		truncate := repository.recoveryTruncate
		if truncate == nil {
			truncate = func(file *os.File, size int64) error { return file.Truncate(size) }
		}
		if err := truncate(file, prefixSize); err != nil {
			return false, fmt.Errorf("discard incomplete Join adaptive decision tail: %w", err)
		}
		repaired = true
	}
	syncFile := repository.recoverySyncFile
	if syncFile == nil {
		syncFile = func(file *os.File) error { return file.Sync() }
	}
	if err := syncFile(file); err != nil {
		return repaired, fmt.Errorf("sync recovered Join adaptive decision journal: %w", err)
	}
	syncDir := repository.recoverySyncDir
	if syncDir == nil {
		syncDir = syncResourceRecoveryTaskConsumerWALDirectoryV1
	}
	if err := syncDir(filepath.Dir(repository.path)); err != nil {
		return repaired, fmt.Errorf("sync recovered Join adaptive decision directory: %w", err)
	}
	repository.loaded = false
	repository.store = nil
	if err := repository.loadLocked(); err != nil {
		return repaired, fmt.Errorf("reload recovered Join adaptive decision journal: %w", err)
	}
	return repaired, nil
}

// acquireFileGateAndRefreshLocked coordinates this repository operation with
// other instances/processes that use the same journal directory, then rebuilds
// the in-memory index from the current file contents. Call with repository.mu held.
func (repository *FileJoinAdaptiveDecisionRepository) acquireFileGateAndRefreshLocked() (func() error, error) {
	acquireGate := repository.acquireGate
	if acquireGate == nil {
		acquireGate = acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1
	}
	release, err := acquireGate(filepath.Dir(repository.path))
	if err != nil {
		return nil, fmt.Errorf("acquire Join adaptive decision file gate: %w", err)
	}
	if err := repository.refreshIfChangedLocked(); err != nil {
		return nil, errors.Join(err, release())
	}
	return release, nil
}

// cloneJoinAdaptiveDecisionStoreForAppend copies the index map and only the
// target workload history. Other histories are immutable after publication
// and can be shared between successive repository snapshots.
func cloneJoinAdaptiveDecisionStoreForAppend(source *JoinAdaptiveDecisionStore, workloadID string) *JoinAdaptiveDecisionStore {
	clone := &JoinAdaptiveDecisionStore{byWorkload: make(map[string][]JoinAdaptiveDecisionRecord)}
	if source == nil {
		return clone
	}
	source.mu.RLock()
	for id, history := range source.byWorkload {
		if id == workloadID {
			clone.byWorkload[id] = append([]JoinAdaptiveDecisionRecord(nil), history...)
		} else {
			clone.byWorkload[id] = history
		}
	}
	source.mu.RUnlock()
	return clone
}

type joinAdaptiveDecisionAppendFile interface {
	Seek(int64, int) (int64, error)
	Write([]byte) (int, error)
	Sync() error
	Truncate(int64) error
	Close() error
}

// appendJoinAdaptiveDecisionBytes writes one complete JSONL record. On write or
// sync failure it attempts to restore the original length and sync that rollback.
func (repository *FileJoinAdaptiveDecisionRepository) appendJournalBytesLocked(file joinAdaptiveDecisionAppendFile, encoded []byte) (os.FileInfo, error) {
	appendBytes := repository.appendJournalBytes
	if appendBytes == nil {
		appendBytes = appendJoinAdaptiveDecisionBytesWithInfo
	}
	return appendBytes(file, encoded)
}

func appendJoinAdaptiveDecisionBytes(file joinAdaptiveDecisionAppendFile, encoded []byte) error {
	_, err := appendJoinAdaptiveDecisionBytesWithInfo(file, encoded)
	return err
}

func appendJoinAdaptiveDecisionBytesWithInfo(file joinAdaptiveDecisionAppendFile, encoded []byte) (os.FileInfo, error) {
	start, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("seek Join adaptive decision file: %w", err), file.Close())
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
			return nil, fmt.Errorf("append Join adaptive decision: %v; rollback failed: %w", writeErr, errors.Join(rollbackErr, closeErr))
		}
		if closeErr != nil {
			return nil, fmt.Errorf("append Join adaptive decision: %v; close after rollback: %w", writeErr, closeErr)
		}
		return nil, fmt.Errorf("append Join adaptive decision: %w", writeErr)
	}
	var info os.FileInfo
	if statter, ok := file.(interface{ Stat() (os.FileInfo, error) }); ok {
		info, err = statter.Stat()
		if err != nil {
			return nil, errors.Join(fmt.Errorf("stat synced Join adaptive decision file: %w", err), file.Close())
		}
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close synced Join adaptive decision file: %w", err)
	}
	return info, nil
}

// Append validates, durably writes, and publishes one decision. The indexed
// validation path avoids copying a retained workload history for single writes.
func (repository *FileJoinAdaptiveDecisionRepository) Append(record JoinAdaptiveDecisionRecord) (retErr error) {
	if repository == nil {
		return fmt.Errorf("Join adaptive decision file repository is nil")
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	releaseGate, err := repository.acquireFileGateAndRefreshLocked()
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, releaseGate()) }()
	duplicate, err := repository.store.validateAppend(record)
	if err != nil {
		return err
	}
	if duplicate {
		return nil
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode Join adaptive decision: %w", err)
	}
	if len(encoded) > maxJoinAdaptiveDecisionRecordBytes {
		return fmt.Errorf("Join adaptive decision record size %d exceeds limit %d", len(encoded), maxJoinAdaptiveDecisionRecordBytes)
	}
	encoded = append(encoded, '\n')
	file, err := openJoinAdaptiveDecisionJournalFile(repository.path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open Join adaptive decision file for append: %w", err)
	}
	if _, err := verifyJoinAdaptiveDecisionJournalFile(repository.path, file); err != nil {
		return errors.Join(err, file.Close())
	}
	info, err := repository.appendJournalBytesLocked(file, encoded)
	if err != nil {
		return err
	}
	if err := verifyJoinAdaptiveDecisionPathIdentity(repository.path, info); err != nil {
		repository.invalidateLoadedMetadataLocked()
		return err
	}
	if err := repository.store.Append(record); err != nil {
		repository.invalidateLoadedMetadataLocked()
		return fmt.Errorf("Join adaptive decision was durably appended but in-memory index update failed: %w", err)
	}
	repository.markLoadedFileCurrentFromInfoLocked(info)
	return nil
}

// AppendBatch validates an ordered batch before touching the journal, writes
// all new records with one file sync, and publishes them to the in-memory
// index only after the durable write succeeds. Exact retries are omitted from
// the write while conflicting or out-of-order records reject the whole batch.
func (repository *FileJoinAdaptiveDecisionRepository) AppendBatch(records []JoinAdaptiveDecisionRecord) (retErr error) {
	if repository == nil {
		return fmt.Errorf("Join adaptive decision file repository is nil")
	}
	if len(records) == 0 {
		return nil
	}
	if len(records) > maxJoinAdaptiveDecisionBatchRecords {
		return fmt.Errorf("Join adaptive decision batch has %d records; limit is %d", len(records), maxJoinAdaptiveDecisionBatchRecords)
	}
	if len(records) == 1 {
		return repository.Append(records[0])
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	releaseGate, err := repository.acquireFileGateAndRefreshLocked()
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, releaseGate()) }()

	// Stage only workloads touched by this batch. Existing histories are
	// detached so validation cannot mutate the published store before commit.
	staged := &JoinAdaptiveDecisionStore{
		byWorkload: make(map[string][]JoinAdaptiveDecisionRecord),
		workloadIndexes: make(map[string]*joinAdaptiveDecisionWorkloadIndex),
	}
	repository.store.mu.RLock()
	for _, record := range records {
		if _, exists := staged.byWorkload[record.WorkloadID]; exists {
			continue
		}
		history := repository.store.byWorkload[record.WorkloadID]
		baseIndex := repository.store.workloadIndexes[record.WorkloadID]
		if len(history) > 0 {
			staged.byWorkload[record.WorkloadID] = []JoinAdaptiveDecisionRecord{history[len(history)-1]}
			if baseIndex == nil {
				// Compatibility fallback for stores created before indexes existed.
				baseIndex = newJoinAdaptiveDecisionWorkloadIndex(history)
			}
		} else {
			staged.byWorkload[record.WorkloadID] = nil
		}
		// The overlay stores only records introduced by this batch. Historical
		// sequence/candidate lookups fall through to the immutable base index.
		staged.workloadIndexes[record.WorkloadID] = &joinAdaptiveDecisionWorkloadIndex{
			bySequence: make(map[uint64]JoinAdaptiveDecisionRecord),
			candidateExecutions: make(map[joinAdaptiveDecisionCandidateKey]struct{}),
			parent: baseIndex,
		}
	}
	repository.store.mu.RUnlock()

	newRecords := make([]JoinAdaptiveDecisionRecord, 0, len(records))
	var encoded bytes.Buffer
	for _, record := range records {
		before := len(staged.byWorkload[record.WorkloadID])
		if err := staged.Append(record); err != nil {
			return fmt.Errorf("validate Join adaptive decision batch: %w", err)
		}
		if len(staged.byWorkload[record.WorkloadID]) == before {
			continue // Exact retry: already durable.
		}
		newRecords = append(newRecords, record)
		line, err := json.Marshal(record)
		if err != nil {
			return fmt.Errorf("encode Join adaptive decision batch: %w", err)
		}
		if len(line) > maxJoinAdaptiveDecisionRecordBytes {
			return fmt.Errorf("Join adaptive decision record size %d exceeds limit %d", len(line), maxJoinAdaptiveDecisionRecordBytes)
		}
		if encoded.Len() > maxJoinAdaptiveDecisionBatchBytes-len(line)-1 {
			return fmt.Errorf("Join adaptive decision batch exceeds encoded byte limit %d", maxJoinAdaptiveDecisionBatchBytes)
		}
		if _, err := encoded.Write(line); err != nil {
			return fmt.Errorf("buffer Join adaptive decision batch: %w", err)
		}
		if err := encoded.WriteByte('\n'); err != nil {
			return fmt.Errorf("terminate Join adaptive decision batch record: %w", err)
		}
	}
	if len(newRecords) == 0 {
		return nil
	}

	file, err := openJoinAdaptiveDecisionJournalFile(repository.path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open Join adaptive decision file for batch append: %w", err)
	}
	if _, err := verifyJoinAdaptiveDecisionJournalFile(repository.path, file); err != nil {
		return errors.Join(err, file.Close())
	}
	info, err := repository.appendJournalBytesLocked(file, encoded.Bytes())
	if err != nil {
		return err
	}
	if err := verifyJoinAdaptiveDecisionPathIdentity(repository.path, info); err != nil {
		repository.invalidateLoadedMetadataLocked()
		return err
	}
	if err := repository.store.publishValidatedBatch(newRecords); err != nil {
		repository.invalidateLoadedMetadataLocked()
		return fmt.Errorf("Join adaptive decision batch was durably appended but in-memory index update failed: %w", err)
	}
	repository.markLoadedFileCurrentFromInfoLocked(info)
	return nil
}

// Snapshot returns a detached, sequence-ordered history for one workload.
func (repository *FileJoinAdaptiveDecisionRepository) Snapshot(workloadID string) (result []JoinAdaptiveDecisionRecord, retErr error) {
	if repository == nil || workloadID == "" {
		return nil, fmt.Errorf("Join adaptive decision file snapshot requires a repository and workload ID")
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	releaseGate, err := repository.acquireFileGateAndRefreshLocked()
	if err != nil { return nil, err }
	defer func() { retErr = errors.Join(retErr, releaseGate()) }()
	return repository.store.Snapshot(workloadID)
}


type joinAdaptiveDecisionCompactionHooks struct {
	beforeTempSync func() error
	beforeRename func() error
	afterRename func() error
	beforeDirectorySync func() error
}

func replaceJoinAdaptiveDecisionFile(path string, contents []byte, hooks joinAdaptiveDecisionCompactionHooks) (bool, error) {
	return replaceJoinAdaptiveDecisionFileWithWriter(path, func(writer io.Writer) error {
		_, err := writer.Write(contents)
		return err
	}, hooks)
}

// replaceJoinAdaptiveDecisionFileWithWriter streams replacement contents into
// the same-directory temporary file before syncing and atomically renaming it.
func replaceJoinAdaptiveDecisionFileWithWriter(path string, writeContents func(io.Writer) error, hooks joinAdaptiveDecisionCompactionHooks) (bool, error) {
	if writeContents == nil {
		return false, fmt.Errorf("Join adaptive decision replacement writer is nil")
	}
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".compact-*")
	if err != nil {
		return false, fmt.Errorf("create Join adaptive decision compaction file: %w", err)
	}
	tempPath := temp.Name()
	keepTemp := true
	defer func() {
		if keepTemp {
			_ = os.Remove(tempPath)
		}
	}()
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return false, fmt.Errorf("set Join adaptive decision compaction permissions: %w", err)
	}
	if err := writeContents(temp); err != nil {
		_ = temp.Close()
		return false, fmt.Errorf("write compacted Join adaptive decision history: %w", err)
	}
	if hooks.beforeTempSync != nil {
		if err := hooks.beforeTempSync(); err != nil {
			_ = temp.Close()
			return false, fmt.Errorf("sync compacted Join adaptive decision history: %w", err)
		}
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return false, fmt.Errorf("sync compacted Join adaptive decision history: %w", err)
	}
	if err := temp.Close(); err != nil {
		return false, fmt.Errorf("close compacted Join adaptive decision history: %w", err)
	}
	if hooks.beforeRename != nil {
		if err := hooks.beforeRename(); err != nil {
			return false, fmt.Errorf("replace Join adaptive decision history: %w", err)
		}
	}
	if err := os.Rename(tempPath, path); err != nil {
		return false, fmt.Errorf("replace Join adaptive decision history: %w", err)
	}
	keepTemp = false
	if hooks.afterRename != nil {
		if err := hooks.afterRename(); err != nil {
			return true, fmt.Errorf("compacted journal was renamed but post-rename hook failed: %w", err)
		}
	}
	directory, err := os.Open(dir)
	if err != nil {
		return true, fmt.Errorf("open Join adaptive decision directory after compaction: %w", err)
	}
	defer directory.Close()
	if hooks.beforeDirectorySync != nil {
		if err := hooks.beforeDirectorySync(); err != nil {
			return true, fmt.Errorf("sync Join adaptive decision directory after compaction: %w", err)
		}
	}
	if err := syncDirectoryHandle(directory); err != nil && !isDirectorySyncUnsupported(err) {
		return true, fmt.Errorf("sync Join adaptive decision directory after compaction: %w", err)
	}
	return true, nil
}

// JoinAdaptiveDecisionCompactionPolicy bounds retained history independently
// for each workload. KeepAfter is inclusive; a zero value disables the age
// cutoff. MaxRecordsPerWorkload is a hard count limit; zero disables it.
// At least one bound must be configured.
type JoinAdaptiveDecisionCompactionPolicy struct {
	KeepAfter time.Time
	MaxRecordsPerWorkload int
}

// Compact is the count-only convenience form of CompactWithPolicy.
func (repository *FileJoinAdaptiveDecisionRepository) Compact(maxRecordsPerWorkload int) (int, error) {
	return repository.CompactWithPolicy(JoinAdaptiveDecisionCompactionPolicy{
		MaxRecordsPerWorkload: maxRecordsPerWorkload,
	})
}

// CompactWithPolicy atomically rewrites the journal, retaining a continuous
// suffix for each workload. The time boundary is inclusive. If both bounds
// are configured, both must be satisfied. Original sequence numbers and
// decision checkpoints are preserved.
func (repository *FileJoinAdaptiveDecisionRepository) CompactWithPolicy(policy JoinAdaptiveDecisionCompactionPolicy) (dropped int, retErr error) {
	if repository == nil {
		return 0, fmt.Errorf("Join adaptive decision file repository is nil")
	}
	if policy.MaxRecordsPerWorkload < 0 {
		return 0, fmt.Errorf("Join adaptive decision compaction record limit cannot be negative")
	}
	if policy.KeepAfter.IsZero() && policy.MaxRecordsPerWorkload == 0 {
		return 0, fmt.Errorf("Join adaptive decision compaction requires an age or record limit")
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	releaseGate, err := repository.acquireFileGateAndRefreshLocked()
	if err != nil { return 0, err }
	defer func() { retErr = errors.Join(retErr, releaseGate()) }()

	sourceInfo, err := os.Lstat(repository.path)
	if err != nil {
		return 0, fmt.Errorf("inspect Join adaptive decision journal before compaction: %w", err)
	}
	if sourceInfo.Mode()&os.ModeSymlink != 0 || !sourceInfo.Mode().IsRegular() {
		return 0, fmt.Errorf("Join adaptive decision compaction requires a regular non-symlink journal")
	}

	workloads := make([]string, 0, len(repository.store.byWorkload))
	for workloadID := range repository.store.byWorkload {
		workloads = append(workloads, workloadID)
	}
	sort.Strings(workloads)

	compacted := &JoinAdaptiveDecisionStore{}
	dropped = 0
	for _, workloadID := range workloads {
		history := repository.store.byWorkload[workloadID]
		start := 0
		if !policy.KeepAfter.IsZero() {
			for start < len(history) && history[start].ObservedAt.Before(policy.KeepAfter) {
				start++
			}
		}
		if policy.MaxRecordsPerWorkload > 0 && len(history)-start > policy.MaxRecordsPerWorkload {
			start = len(history) - policy.MaxRecordsPerWorkload
		}
		// Keep the newest checkpoint for every workload even when the age
		// cutoff is later than its newest observation. Without it, the next
		// append would lose its sequence and incumbent-lineage anchor.
		if start == len(history) {
			start = len(history) - 1
		}
		dropped += start
		for _, record := range history[start:] {
			if err := compacted.Append(record); err != nil {
				return 0, fmt.Errorf("validate compacted Join adaptive decision history for %q: %w", workloadID, err)
			}
		}
	}
	if dropped == 0 {
		return 0, nil
	}

	hooks := repository.compactionHooks
	beforeRename := hooks.beforeRename
	hooks.beforeRename = func() error {
		if beforeRename != nil {
			if err := beforeRename(); err != nil {
				return err
			}
		}
		currentInfo, err := os.Lstat(repository.path)
		if err != nil {
			return fmt.Errorf("inspect Join adaptive decision journal before compaction rename: %w", err)
		}
		if currentInfo.Mode()&os.ModeSymlink != 0 || !currentInfo.Mode().IsRegular() || !os.SameFile(sourceInfo, currentInfo) {
			return fmt.Errorf("Join adaptive decision journal path changed during compaction; refusing to replace the new path target")
		}
		return nil
	}
	replaced, err := replaceJoinAdaptiveDecisionFileWithWriter(repository.path, func(destination io.Writer) error {
		writer := bufio.NewWriter(destination)
		encoder := json.NewEncoder(writer)
		for _, workloadID := range workloads {
			for _, record := range compacted.byWorkload[workloadID] {
				if err := encoder.Encode(record); err != nil {
					return fmt.Errorf("encode compacted Join adaptive decision history: %w", err)
				}
			}
		}
		if err := writer.Flush(); err != nil {
			return fmt.Errorf("flush compacted Join adaptive decision history: %w", err)
		}
		return nil
	}, hooks)
	if replaced {
		repository.store = compacted
		repository.markLoadedFileCurrentLocked()
	}
	if err != nil {
		if replaced {
			return dropped, err
		}
		return 0, err
	}
	return dropped, nil
}
