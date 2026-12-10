package runtime

import (
	"errors"
	"strings"
	"testing"
)

func TestExpandRetriesWorkingSetRefundBeforeReplayingPendingNestedRow(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(42)})
	outerRow := mustRecord(t, RecordField{Name: "items", Value: NullValue()})
	iterator := &expandTableColumnIterator{
		column: "items",
		fields: []string{"value"},
		outputNames: []string{"value"},
		outerColumnCount: 1,
		pendingOuter: outerRow,
		nested: &sliceTableIterator{},
		pendingNestedRow: nestedRow,
		hasPendingNestedRow: true,
		workingSet: workingSet,
	}

	if row, ok, err := iterator.Next(ctx); ok || err == nil ||
		!strings.Contains(err.Error(), "working set cleanup retry") {
		t.Fatalf("first Next() = (%v, %t, %v), want retryable working-set cleanup error", row, ok, err)
	}
	if iterator.workingSet != workingSet || !iterator.hasPendingNestedRow ||
		iterator.pendingNestedRow.Kind() != KindRecord {
		t.Fatal("failed refund lost its owner or the uncommitted nested row")
	}

	repairWorkingSetReleaseFailure(t, ctx)
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next after repair = (%v, %t, %v), want the pending expanded row", row, ok, err)
	}
	value, found := row.Field("value")
	if !found || value.String() != "42" {
		t.Fatalf("expanded value=%v found=%t, want 42", value, found)
	}
	if iterator.workingSet != nil || iterator.hasPendingNestedRow {
		t.Fatal("successful retry retained the working set or replayed row")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after expanded row=%d, want 0", got)
	}
}

func TestExpandCloseRetriesWorkingSetAndOuterIteratorIndependently(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	outerFailure := errors.New("Expand outer close failure")
	outer := &p1978CleanupChainLeaf{pending: true, firstErr: outerFailure}
	iterator := &expandTableColumnIterator{
		outer: outer,
		workingSet: workingSet,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, outerFailure) ||
		!strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want independent working-set and outer Close failures", firstErr)
	}
	if iterator.workingSet != workingSet || iterator.outer != outer ||
		!iterator.tableIteratorCleanupPending() || outer.closeCalls != 1 {
		t.Fatal("first Close lost one of the pending cleanup owners")
	}

	repairWorkingSetReleaseFailure(t, ctx)
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after repair=%v, want successful cleanup", err)
	}
	if iterator.workingSet != nil || iterator.outer != nil ||
		iterator.tableIteratorCleanupPending() || outer.pending || outer.closeCalls != 2 {
		t.Fatal("retry did not release both owners exactly once")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after cleanup=%d, want 0", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v, want nil", err)
	}
	if outer.closeCalls != 2 {
		t.Fatalf("idempotent Close replayed outer callback: calls=%d", outer.closeCalls)
	}
}
