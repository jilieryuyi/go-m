package runtime

import (
	"context"
	"fmt"
)

// TableIncrementalTaskResultPageVisitor receives one detached record at a
// time. Returning an error stops the scan immediately.
type TableIncrementalTaskResultPageVisitor func(TableIncrementalTaskExecutionResult) error

// TableIncrementalTaskResultScanSummary describes the exact journal generation
// traversed by ScanTableIncrementalTaskResults.
type TableIncrementalTaskResultScanSummary struct {
	RunID string
	SnapshotID string
	RecordsVisited int
	PagesVisited int
}

// ScanTableIncrementalTaskResults traverses a run using bounded pages. Every
// page must belong to the same content-derived snapshot, and keys must be
// strictly increasing across page boundaries. The context is checked before
// each page and each visitor call.
//
// This helper bounds consumer memory, but does not make a multi-call storage
// snapshot atomic. The pager's snapshot token detects mutations between pages;
// implementations must continue to honor that token for the guarantee to hold.
func ScanTableIncrementalTaskResults(
	ctx context.Context,
	pager TableIncrementalTaskResultPager,
	runID string,
	pageSize int,
	visit TableIncrementalTaskResultPageVisitor,
) (TableIncrementalTaskResultScanSummary, error) {
	summary := TableIncrementalTaskResultScanSummary{RunID: runID}
	if ctx == nil { return summary, fmt.Errorf("scan context must not be nil") }
	if pager == nil { return summary, fmt.Errorf("task result pager must not be nil") }
	if runID == "" { return summary, fmt.Errorf("run ID must not be empty") }
	if pageSize < minTaskResultPageSize || pageSize > maxTaskResultPageSize {
		return summary, fmt.Errorf("page size must be between %d and %d", minTaskResultPageSize, maxTaskResultPageSize)
	}
	if visit == nil { return summary, fmt.Errorf("task result visitor must not be nil") }

	cursor := ""
	seenCursors := make(map[string]struct{})
	lastKey := ""
	for {
		if err := ctx.Err(); err != nil { return summary, err }
		page, err := pager.ListByRunPage(runID, cursor, pageSize)
		if err != nil { return summary, err }
		if page.SnapshotID == "" { return summary, fmt.Errorf("task result page has an empty snapshot ID") }
		if summary.SnapshotID == "" {
			summary.SnapshotID = page.SnapshotID
		} else if page.SnapshotID != summary.SnapshotID {
			return summary, ErrTableIncrementalTaskResultScanChanged
		}
		if len(page.Records) > pageSize { return summary, fmt.Errorf("task result page exceeded requested page size") }
		for _, record := range page.Records {
			if err := ctx.Err(); err != nil { return summary, err }
			if record.RunID != runID { return summary, fmt.Errorf("task result page contains record from run %q", record.RunID) }
			if record.IdempotencyKey == "" || (lastKey != "" && record.IdempotencyKey <= lastKey) {
				return summary, fmt.Errorf("task result page is not strictly ordered by idempotency key")
			}
			if err := visit(cloneTaskExecutionResult(record)); err != nil { return summary, err }
			lastKey = record.IdempotencyKey
			summary.RecordsVisited++
		}
		summary.PagesVisited++
		if page.NextCursor == "" { return summary, nil }
		if _, exists := seenCursors[page.NextCursor]; exists {
			return summary, fmt.Errorf("task result pager repeated a continuation cursor")
		}
		seenCursors[page.NextCursor] = struct{}{}
		cursor = page.NextCursor
	}
}
