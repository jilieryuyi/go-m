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


type p101995ExpandSingleRowIterator struct {
	row Value
	nextCalls int
	closeCalls int
	delivered bool
}

func (it *p101995ExpandSingleRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.delivered { return Value{}, false, nil }
	it.delivered = true
	return it.row, true, nil
}

func (it *p101995ExpandSingleRowIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p101995ExpandSingleRowIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandNextRetainsRealOutputWhenWorkingSetRefundFailsDuringFieldEvaluation(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "items", Value: NullValue()},
	)
	fieldCalls := 0
	nestedRow := lazyRecordValue([]LazyRecordField{{
		Name: "value",
		Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				// Expand reserves 48 bytes of fixed overhead, two outer
				// fields, one selected nested field, and two output fields.
				// Corrupt exactly this token's aggregate balance after the
				// real lazy field has been evaluated but before deferred
				// working-set Release runs.
				if !eval.releaseBytes(168) {
					t.Fatal("failed to inject refund failure during lazy field evaluation")
				}
			}
			return NumberFromInt64(99), nil
		}),
	}})
	nested := &p101995ExpandSingleRowIterator{row: nestedRow}
	iterator := &expandTableColumnIterator{
		column: "items",
		fields: []string{"value"},
		outputNames: []string{"value"},
		optionalFields: map[string]bool{},
		outerColumnCount: 2,
		pendingOuter: outerRow,
		nested: nested,
	}

	if row, ok, err := iterator.Next(ctx); ok || err == nil ||
		!strings.Contains(err.Error(), "working set cleanup") {
		t.Fatalf("first Next() = (%v, %t, %v), want deferred working-set refund failure", row, ok, err)
	}
	if iterator.workingSet == nil || !iterator.hasPendingNestedRow ||
		iterator.pendingNestedRow.Kind() != KindRecord {
		t.Fatal("real Next lost its working-set owner or uncommitted nested row")
	}
	if nested.nextCalls != 1 || fieldCalls != 1 {
		t.Fatalf("nested Next calls=%d field evaluations=%d, want 1/1", nested.nextCalls, fieldCalls)
	}

	// Restore only the aggregate ledger. The original reservation token
	// remains owned by Expand and must perform the actual refund on retry.
	if err := ctx.consumeBytes(168); err != nil {
		t.Fatalf("repair aggregate ledger: %v", err)
	}
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next after repair = (%v, %t, %v), want original expanded row", row, ok, err)
	}
	value, found := row.Field("value")
	if !found || value.String() != "99" {
		t.Fatalf("expanded value=%v found=%t, want 99", value, found)
	}
	if iterator.workingSet != nil || iterator.hasPendingNestedRow ||
		nested.nextCalls != 1 || fieldCalls != 1 {
		t.Fatal("retry did not publish the retained row exactly once")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry=%d, want 0", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after successful retry: %v", err)
	}
	if nested.closeCalls != 1 {
		t.Fatalf("nested Close calls=%d, want 1", nested.closeCalls)
	}
}


func TestValidatingIteratorRetriesExpandTableWorkingSetCleanupWithoutClosingPipeline(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "items", Value: NullValue()},
	)
	fieldCalls := 0
	nestedRow := lazyRecordValue([]LazyRecordField{{
		Name: "value",
		Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 && !eval.releaseBytes(168) {
				t.Fatal("failed to inject working-set refund failure")
			}
			return NumberFromInt64(99), nil
		}),
	}})
	nested := &p101995ExpandSingleRowIterator{row: nestedRow}
	expand := &expandTableColumnIterator{
		column: "items",
		fields: []string{"value"},
		outputNames: []string{"value"},
		optionalFields: map[string]bool{},
		outerColumnCount: 2,
		pendingOuter: outerRow,
		nested: nested,
	}
	// This is the same wrapper boundary installed by Table.Iterate. It must
	// preserve a transient cleanup failure from the operator beneath it.
	iterator := &validatingTableIterator{
		inner: expand,
		columns: []TableColumn{{Name: "id"}, {Name: "value"}},
		normalizeRows: false,
	}

	if row, ok, err := iterator.Next(ctx); ok || err == nil ||
		!errors.Is(err, ErrTableWorkingSetCleanup) {
		t.Fatalf("first Next = (%v, %t, %v), want retryable cleanup error", row, ok, err)
	}
	if iterator.closed || expand.closed || !expand.hasPendingNestedRow ||
		expand.workingSet == nil || nested.nextCalls != 1 || fieldCalls != 1 {
		t.Fatal("validating wrapper closed the pipeline or lost the pending expansion state")
	}

	if err := ctx.consumeBytes(168); err != nil {
		t.Fatalf("repair aggregate ledger: %v", err)
	}
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next = (%v, %t, %v), want retained expanded row", row, ok, err)
	}
	value, found := row.Field("value")
	if !found || value.String() != "99" {
		t.Fatalf("expanded value=%v found=%t, want 99", value, found)
	}
	if nested.nextCalls != 1 || fieldCalls != 1 {
		t.Fatalf("nested Next calls=%d field evaluations=%d, want 1/1", nested.nextCalls, fieldCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
	if nested.closeCalls != 1 || iterator.tableIteratorCleanupPending() {
		t.Fatalf("nested closes=%d cleanup pending=%t, want 1/false", nested.closeCalls, iterator.tableIteratorCleanupPending())
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cleanup=%d, want 0", got)
	}
}


// P10-1996 keeps the same working-set owner and nested row reachable across
// multiple failed refund attempts. Re-entering Next must not advance the
// nested cursor or re-run a lazy field thunk until the refund is repaired.
func TestExpandRetainsWorkingSetAcrossRepeatedRefundFailures(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "items", Value: NullValue()},
	)
	fieldCalls := 0
	nestedRow := lazyRecordValue([]LazyRecordField{{
		Name: "value",
		Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 && !eval.releaseBytes(168) {
				t.Fatal("failed to inject repeated working-set refund failure")
			}
			return NumberFromInt64(123), nil
		}),
	}})
	nested := &p101995ExpandSingleRowIterator{row: nestedRow}
	iterator := &expandTableColumnIterator{
		column: "items",
		fields: []string{"value"},
		outputNames: []string{"value"},
		optionalFields: map[string]bool{},
		outerColumnCount: 2,
		pendingOuter: outerRow,
		nested: nested,
	}

	if row, ok, err := iterator.Next(ctx); ok || err == nil ||
		!errors.Is(err, ErrTableWorkingSetCleanup) {
		t.Fatalf("first Next = (%v, %t, %v), want deferred refund failure", row, ok, err)
	}
	owner := iterator.workingSet
	if owner == nil || !iterator.hasPendingNestedRow ||
		nested.nextCalls != 1 || fieldCalls != 1 {
		t.Fatal("first failed refund lost the working-set owner or pending nested row")
	}

	if row, ok, err := iterator.Next(ctx); ok || err == nil ||
		!errors.Is(err, ErrTableWorkingSetCleanup) ||
		!strings.Contains(err.Error(), "cleanup retry") {
		t.Fatalf("second Next = (%v, %t, %v), want another retryable refund failure", row, ok, err)
	}
	if iterator.workingSet != owner || !iterator.hasPendingNestedRow ||
		nested.nextCalls != 1 || fieldCalls != 1 {
		t.Fatal("second failed refund replaced the owner, advanced the cursor, or repeated field evaluation")
	}

	// Repair the aggregate ledger only after two failed Release attempts.
	if err := ctx.consumeBytes(168); err != nil {
		t.Fatalf("repair aggregate ledger: %v", err)
	}
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next after repair = (%v, %t, %v), want original expanded row", row, ok, err)
	}
	value, found := row.Field("value")
	if !found || value.String() != "123" {
		t.Fatalf("expanded value=%v found=%t, want 123", value, found)
	}
	if iterator.workingSet != nil || iterator.hasPendingNestedRow ||
		nested.nextCalls != 1 || fieldCalls != 1 {
		t.Fatal("recovered Next did not publish the original row exactly once")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after recovered output=%d, want 0", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after recovered output: %v", err)
	}
	if nested.closeCalls != 1 {
		t.Fatalf("nested Close calls=%d, want exactly 1", nested.closeCalls)
	}
}


// P10-2021 exercises all independently owned cleanup resources together:
// the working-set reservation, nested iterator, and outer iterator. A
// successful owner must detach even while the other two remain retryable.
func TestExpandCloseRetriesWorkingSetNestedAndOuterAsIndependentOwners(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	nestedFailure := errors.New("Expand nested cleanup pending")
	outerFailure := errors.New("Expand outer cleanup pending")
	nested := &p1976ExpandRetryCloseIterator{
		closeFailure: nestedFailure, failures: 1, pending: true,
	}
	outer := &p1976ExpandRetryCloseIterator{
		closeFailure: outerFailure, failures: 2, pending: true,
	}
	iterator := &expandTableColumnIterator{
		workingSet: workingSet,
		nested: nested,
		outer: outer,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, nestedFailure) ||
		!errors.Is(firstErr, outerFailure) ||
		!strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want working-set, nested, and outer cleanup errors", firstErr)
	}
	if iterator.workingSet != workingSet || iterator.nested != nested || iterator.outer != outer {
		t.Fatal("first Close lost one or more independently pending owners")
	}
	if nested.closeCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("first close calls nested=%d outer=%d, want 1/1", nested.closeCalls, outer.closeCalls)
	}

	// Repair the reservation ledger. The nested iterator succeeds on this
	// attempt, while the outer iterator remains pending for one more retry.
	repairWorkingSetReleaseFailure(t, ctx)
	secondErr := iterator.Close()
	if !errors.Is(secondErr, outerFailure) {
		t.Fatalf("second Close=%v, want only the still-pending outer failure", secondErr)
	}
	if errors.Is(secondErr, nestedFailure) ||
		strings.Contains(secondErr.Error(), "working set close cleanup") {
		t.Fatalf("second Close retained resolved cleanup diagnostics: %v", secondErr)
	}
	if iterator.workingSet != nil || iterator.nested != nil || iterator.outer != outer {
		t.Fatal("second Close did not detach the two completed owners independently")
	}
	if nested.closeCalls != 2 || outer.closeCalls != 2 {
		t.Fatalf("second close calls nested=%d outer=%d, want 2/2", nested.closeCalls, outer.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after working-set recovery=%d, want 0", got)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close=%v, want success", err)
	}
	if iterator.tableIteratorCleanupPending() || iterator.outer != nil {
		t.Fatal("final Close retained ownership after all cleanup completed")
	}
	if nested.closeCalls != 2 || outer.closeCalls != 3 {
		t.Fatalf("final close calls nested=%d outer=%d, want 2/3", nested.closeCalls, outer.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v", err)
	}
	if nested.closeCalls != 2 || outer.closeCalls != 3 {
		t.Fatal("idempotent Close replayed a completed child callback")
	}
}
