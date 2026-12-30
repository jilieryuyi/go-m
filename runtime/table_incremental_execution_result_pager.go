package runtime

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

var ErrTableIncrementalTaskResultScanChanged = errors.New("task result scan changed between pages")

const (
	minTaskResultPageSize = 1
	maxTaskResultPageSize = 1000
)

type TableIncrementalTaskResultPage struct {
	Records []TableIncrementalTaskExecutionResult
	NextCursor string
	SnapshotID string
}

type taskResultPageCursor struct {
	Version int `json:"v"`
	RunID string `json:"runId"`
	SnapshotID string `json:"snapshotId"`
	AfterKey string `json:"afterKey"`
}

// TableIncrementalTaskResultPager is an optional cursor-scanning capability.
// Cursors are bound to both a RunID and a content-derived scan generation.
type TableIncrementalTaskResultPager interface {
	ListByRunPage(runID, cursor string, limit int) (TableIncrementalTaskResultPage, error)
}

func (s *MemoryTableIncrementalTaskResultStore) ListByRunPage(runID, cursor string, limit int) (TableIncrementalTaskResultPage, error) {
	records, err := s.ListByRun(runID)
	if err != nil { return TableIncrementalTaskResultPage{}, err }
	return paginateTaskResults(runID, records, cursor, limit)
}

func (s *FileTableIncrementalTaskResultStore) ListByRunPage(runID, cursor string, limit int) (TableIncrementalTaskResultPage, error) {
	records, err := s.ListByRun(runID)
	if err != nil { return TableIncrementalTaskResultPage{}, err }
	return paginateTaskResults(runID, records, cursor, limit)
}

func paginateTaskResults(runID string, records []TableIncrementalTaskExecutionResult, cursor string, limit int) (TableIncrementalTaskResultPage, error) {
	if runID == "" { return TableIncrementalTaskResultPage{}, fmt.Errorf("run ID must not be empty") }
	if limit < minTaskResultPageSize || limit > maxTaskResultPageSize {
		return TableIncrementalTaskResultPage{}, fmt.Errorf("page size must be between %d and %d", minTaskResultPageSize, maxTaskResultPageSize)
	}
	snapshotID, err := taskResultScanSnapshotID(records)
	if err != nil { return TableIncrementalTaskResultPage{}, err }
	afterKey := ""
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil { return TableIncrementalTaskResultPage{}, fmt.Errorf("invalid task result cursor: %w", err) }
		var decoded taskResultPageCursor
		if err := json.Unmarshal(raw, &decoded); err != nil { return TableIncrementalTaskResultPage{}, fmt.Errorf("invalid task result cursor: %w", err) }
		if decoded.Version != 1 || decoded.RunID != runID || decoded.SnapshotID == "" || decoded.AfterKey == "" {
			return TableIncrementalTaskResultPage{}, fmt.Errorf("task result cursor identity is invalid")
		}
		if decoded.SnapshotID != snapshotID { return TableIncrementalTaskResultPage{}, ErrTableIncrementalTaskResultScanChanged }
		afterKey = decoded.AfterKey
	}
	start := 0
	if afterKey != "" {
		for start < len(records) && records[start].IdempotencyKey <= afterKey { start++ }
		if start == 0 || records[start-1].IdempotencyKey != afterKey {
			return TableIncrementalTaskResultPage{}, fmt.Errorf("task result cursor position no longer exists")
		}
	}
	end := start + limit
	if end > len(records) { end = len(records) }
	page := TableIncrementalTaskResultPage{
		Records: make([]TableIncrementalTaskExecutionResult, end-start),
		SnapshotID: snapshotID,
	}
	for i := start; i < end; i++ { page.Records[i-start] = cloneTaskExecutionResult(records[i]) }
	if end < len(records) {
		next := taskResultPageCursor{Version:1, RunID:runID, SnapshotID:snapshotID, AfterKey:records[end-1].IdempotencyKey}
		raw, err := json.Marshal(next)
		if err != nil { return TableIncrementalTaskResultPage{}, err }
		page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	return page, nil
}

func taskResultScanSnapshotID(records []TableIncrementalTaskExecutionResult) (string, error) {
	hash := sha256.New()
	for _, record := range records {
		data, err := json.Marshal(record)
		if err != nil { return "", err }
		// JSON object bytes are length-delimited to avoid ambiguous concatenation.
		var length [8]byte
		n := uint64(len(data))
		for i := 7; i >= 0; i-- { length[i] = byte(n); n >>= 8 }
		if _, err := hash.Write(length[:]); err != nil { return "", err }
		if _, err := hash.Write(data); err != nil { return "", err }
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
