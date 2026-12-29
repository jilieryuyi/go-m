package runtime

import (
	"context"
	"fmt"
)

// TableIncrementalTaskResultPageVisitor receives one detached record at a
// time. Returning an error stops the scan immediately.
type TableIncrementalTaskResultPageVisitor func(TableIncrementalTaskExecutionResult) error

// TableIncrementalTaskResultScanSummary describes a bounded journal traversal.
// NextCursor is the continuation token after the last fully consumed page.
type TableIncrementalTaskResultScanSummary struct {
	RunID string
	SnapshotID string
	NextCursor string
	RecordsVisited int
	PagesVisited int
}

// ScanTableIncrementalTaskResults traverses a run from its first page.
func ScanTableIncrementalTaskResults(
	ctx context.Context,
	pager TableIncrementalTaskResultPager,
	runID string,
	pageSize int,
	visit TableIncrementalTaskResultPageVisitor,
) (TableIncrementalTaskResultScanSummary, error) {
	return ResumeScanTableIncrementalTaskResults(ctx, pager, runID, pageSize, "", "", visit)
}

// ResumeScanTableIncrementalTaskResults resumes a prior scan using its
// snapshot ID and continuation cursor. Pass both as empty strings to start
// from the beginning. Persist SnapshotID and NextCursor only after the visitor
// has successfully consumed the complete page.
//
// A visitor can be called again for records in the current page if it returns
// an error or the context is cancelled partway through that page. Visitors
// should therefore be idempotent. This is at-least-once page replay, not an
// exactly-once callback protocol.
func ResumeScanTableIncrementalTaskResults(
	ctx context.Context,
	pager TableIncrementalTaskResultPager,
	runID string,
	pageSize int,
	snapshotID string,
	cursor string,
	visit TableIncrementalTaskResultPageVisitor,
) (TableIncrementalTaskResultScanSummary, error) {
	summary := TableIncrementalTaskResultScanSummary{RunID: runID, SnapshotID: snapshotID, NextCursor: cursor}
	if ctx == nil { return summary, fmt.Errorf("scan context must not be nil") }
	if pager == nil { return summary, fmt.Errorf("task result pager must not be nil") }
	if runID == "" { return summary, fmt.Errorf("run ID must not be empty") }
	if pageSize < minTaskResultPageSize || pageSize > maxTaskResultPageSize {
		return summary, fmt.Errorf("page size must be between %d and %d", minTaskResultPageSize, maxTaskResultPageSize)
	}
	if visit == nil { return summary, fmt.Errorf("task result visitor must not be nil") }
	if (snapshotID == "") != (cursor == "") {
		return summary, fmt.Errorf("snapshot ID and continuation cursor must be supplied together")
	}

	seenCursors := make(map[string]struct{})
	if cursor != "" { seenCursors[cursor] = struct{}{} }
	lastKey := ""
	for {
		if err := ctx.Err(); err != nil { return summary, err }
		page, err := pager.ListByRunPage(runID, summary.NextCursor, pageSize)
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
		summary.NextCursor = page.NextCursor
		if page.NextCursor == "" { return summary, nil }
		if _, exists := seenCursors[page.NextCursor]; exists {
			return summary, fmt.Errorf("task result pager repeated a continuation cursor")
		}
		seenCursors[page.NextCursor] = struct{}{}
	}
}
