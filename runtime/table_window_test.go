package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestTableSliceRowsLazyConsumesOnlyRequestedWindow(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}),
	}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	window, err := source.SliceRowsLazy(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 0 {
		t.Fatal("window opened source before consumption")
	}
	ctx := NewEvaluationContext()
	got, err := window.ToRecordsWithContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	items, err := got.ListWithContext(ctx)
	if err != nil { t.Fatal(err) }
	if len(items) != 2 {
		t.Fatalf("window length = %d", len(items))
	}
	first, _ := items[0].Field("id")
	second, _ := items[1].Field("id")
	if first.String() != "2" || second.String() != "3" {
		t.Fatalf("window values = %s, %s", first, second)
	}
	if ctx.RowsConsumed() != 5 {
		// Three source rows (one skipped and two emitted) plus two output rows
		// pass through their respective validators.
		t.Fatalf("consumed rows = %d, want 5", ctx.RowsConsumed())
	}
	if factoryCalls != 1 {
		t.Fatalf("factory calls = %d, want 1", factoryCalls)
	}
}

func TestTableTakeSkipLazyAndEmptyWindow(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	taken, err := source.TakeRowsLazy(1)
	if err != nil {
		t.Fatal(err)
	}
	count, err := taken.CountRows(NewEvaluationContext())
	if err != nil || count != 1 {
		t.Fatalf("take count = %d, %v", count, err)
	}
	skipped, err := source.SkipRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}
	values, err := skipped.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	items, err := values.ListWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if len(items) != 1 {
		t.Fatalf("skip result length = %d", len(items))
	}
	last, _ := items[0].Field("id")
	if last.String() != "3" {
		t.Fatalf("skip result = %s", last)
	}
	empty, err := source.TakeRowsLazy(0)
	if err != nil {
		t.Fatal(err)
	}
	before := factoryCalls
	if count, err := empty.CountRows(NewEvaluationContext()); err != nil || count != 0 {
		t.Fatalf("empty take = %d, %v", count, err)
	}
	if factoryCalls != before {
		t.Fatal("zero-row window opened its source")
	}
}

func TestTableSliceRowsLazyValidationAndRepeatability(t *testing.T) {
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.SliceRowsLazy(-1, 1); err == nil {
		t.Fatal("expected negative offset error")
	}
	if _, err := source.SliceRowsLazy(0, -2); err == nil {
		t.Fatal("expected invalid limit error")
	}
	window, err := source.SliceRowsLazy(1, -1)
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		count, err := window.CountRows(NewEvaluationContext())
		if err != nil || count != 1 {
			t.Fatalf("pass %d count = %d, %v", pass, count, err)
		}
	}
}


func TestTableAdjacentWindowsFuseAndPreserveBounds(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(5)}),
	}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	first, err := source.SliceRowsLazy(1, 3)
	if err != nil {
		t.Fatal(err)
	}
	second, err := first.SliceRowsLazy(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 0 {
		t.Fatal("constructing adjacent windows opened the source")
	}
	plan := second.Plan()
	if plan.Operation != "Window" || plan.Details != "offset=2, limit=1" {
		t.Fatalf("fused window plan = %#v", plan)
	}
	if len(plan.Children) != 1 || plan.Children[0].Operation != "LazySource" {
		t.Fatalf("adjacent windows were not fused: %#v", plan.Children)
	}

	materialized, err := second.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if materialized.RowCount() != 1 {
		t.Fatalf("fused window row count = %d", materialized.RowCount())
	}
	id, _ := materialized.Rows()[0].Field("id")
	if id.String() != "3" {
		t.Fatalf("fused window value = %s, want 3", id)
	}
	if factoryCalls != 1 {
		t.Fatalf("source factory calls = %d, want 1", factoryCalls)
	}
}

func TestTableAdjacentWindowsRespectExhaustedAndUnboundedLimits(t *testing.T) {
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	bounded, err := source.SliceRowsLazy(0, 2)
	if err != nil {
		t.Fatal(err)
	}
	exhausted, err := bounded.SliceRowsLazy(2, -1)
	if err != nil {
		t.Fatal(err)
	}
	if exhausted.Plan().Details != "offset=2, limit=0" {
		t.Fatalf("exhausted plan = %#v", exhausted.Plan())
	}
	unbounded, err := source.SliceRowsLazy(2, -1)
	if err != nil {
		t.Fatal(err)
	}
	tail, err := unbounded.SliceRowsLazy(3, 4)
	if err != nil {
		t.Fatal(err)
	}
	if tail.Plan().Details != "offset=5, limit=4" {
		t.Fatalf("unbounded composition = %#v", tail.Plan())
	}
}


func TestWindowIteratorCloseIsIdempotentAndDetachesSource(t *testing.T) {
	closeErr := fmt.Errorf("window source close failed")
	source := &closeTrackingGroupIterator{closeErr: closeErr}
	iterator := &windowTableIterator{inner: source}
	if err := iterator.Close(); err != closeErr { t.Fatalf("first Close = %v; want %v", err, closeErr) }
	if err := iterator.Close(); err != closeErr { t.Fatalf("second Close = %v; want cached %v", err, closeErr) }
	if source.closeCalls != 1 { t.Fatalf("source Close calls = %d; want 1", source.closeCalls) }
	if iterator.inner != nil { t.Fatal("Window retained upstream iterator after Close") }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != closeErr || ok {
		t.Fatalf("Next after Close = (ok=%v, err=%v); want cached close error", ok, err)
	}
}

func TestWindowIteratorClosesSourceOnExhaustion(t *testing.T) {
	closeErr := fmt.Errorf("window EOF close failed")
	source := &closeTrackingGroupIterator{closeErr: closeErr}
	iterator := &windowTableIterator{inner: source}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != closeErr {
		t.Fatalf("Next at EOF = (ok=%v, err=%v); want close error %v", ok, err, closeErr)
	}
	if source.closeCalls != 1 { t.Fatalf("source Close calls = %d; want 1", source.closeCalls) }
	if iterator.inner != nil { t.Fatal("Window retained upstream iterator after EOF") }
}


func TestWindowIteratorChecksCancellationBeforeEverySourceRead(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	for _, test := range []struct {
		name string
		skip int
	}{
		{name: "skip phase", skip: 1},
		{name: "output phase", skip: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := &lastNCountingIterator{rows: rows}
			iterator := &windowTableIterator{inner: source, skip: test.skip}
			host, cancel := context.WithCancel(context.Background())
			cancel()
			cancelledContext := NewEvaluationContextWithContext(host)

			_, ok, err := iterator.Next(cancelledContext)
			if ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled Next = (ok:%t, err:%v); want context.Canceled", ok, err)
			}
			if source.index != 0 {
				t.Fatalf("source advanced %d rows after cancellation; want 0", source.index)
			}
			if source.closeCalls != 0 {
				t.Fatalf("source close calls = %d; transient cancellation must leave it open", source.closeCalls)
			}

			row, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok:%t, err:%v)", ok, err)
			}
			id, _ := row.Field("id")
			want := "1"
			if test.skip == 1 { want = "2" }
			if id.String() != want {
				t.Fatalf("retry row id = %s; want %s", id, want)
			}
			if source.index != test.skip+1 {
				t.Fatalf("source advanced %d rows after retry; want %d", source.index, test.skip+1)
			}
			if err := iterator.Close(); err != nil {
				t.Fatal(err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source close calls after explicit close = %d; want 1", source.closeCalls)
			}
		})
	}
}


type windowCancelAfterReadIterator struct {
	rows []Value
	index int
	cancel context.CancelFunc
	closeCalls int
}

func (it *windowCancelAfterReadIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	if it.index == 1 && it.cancel != nil { it.cancel() }
	return row, true, nil
}

func (it *windowCancelAfterReadIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *windowCancelAfterReadIterator) tableIteratorCleanupPending() bool { return false }

func TestWindowIteratorPreservesSkipProgressWhenCancellationOccursMidSkip(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	host, cancel := context.WithCancel(context.Background())
	source := &windowCancelAfterReadIterator{rows: rows, cancel: cancel}
	iterator := &windowTableIterator{inner: source, skip: 2}

	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next during skip = (ok:%t, err:%v); want context.Canceled", ok, err)
	}
	if source.index != 1 {
		t.Fatalf("source reads before cancellation = %d; want 1", source.index)
	}
	if iterator.skip != 1 {
		t.Fatalf("remaining skip after cancellation = %d; want 1", iterator.skip)
	}
	if source.closeCalls != 0 {
		t.Fatalf("source close calls = %d; transient cancellation must leave it open", source.closeCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok:%t, err:%v)", ok, err)
	}
	id, _ := row.Field("id")
	if id.String() != "3" {
		t.Fatalf("retry row id = %s; want 3", id)
	}
	if source.index != 3 {
		t.Fatalf("source reads after retry = %d; want 3", source.index)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if source.closeCalls != 1 {
		t.Fatalf("source close calls after retry = %d; want 1", source.closeCalls)
	}
}

func TestWindowIteratorPreservesOutputRowWhenHostCancelsDuringRead(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	host, cancel := context.WithCancel(context.Background())
	source := &windowCancelAfterReadIterator{rows: rows, cancel: cancel}
	iterator := &windowTableIterator{inner: source}

	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next during output read = (ok:%t, err:%v); want context.Canceled", ok, err)
	}
	if source.index != 1 || !iterator.hasPendingRow || iterator.closed {
		t.Fatalf("state after cancellation: reads=%d pending=%t closed=%t; want 1/true/false", source.index, iterator.hasPendingRow, iterator.closed)
	}
	id, exists := iterator.pendingRow.Field("id")
	if !exists || id.String() != "1" {
		t.Fatalf("pending row id = %v, exists=%t; want 1", id, exists)
	}
	if source.closeCalls != 0 {
		t.Fatalf("source close calls = %d; transient cancellation must leave it open", source.closeCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok:%t, err:%v); want retained row", ok, err)
	}
	gotID, exists := row.Field("id")
	if !exists || gotID.String() != "1" {
		t.Fatalf("retry row id = %v, exists=%t; want 1", gotID, exists)
	}
	if source.index != 1 || iterator.hasPendingRow {
		t.Fatalf("retry reread source or retained stale row: reads=%d pending=%t", source.index, iterator.hasPendingRow)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source close calls = %d; want 1", source.closeCalls)
	}
}

type windowCancelSequenceIterator struct {
	rows []Value
	index int
	cancelAt map[int]context.CancelFunc
	closeCalls int
}

func (it *windowCancelSequenceIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	if cancel := it.cancelAt[it.index]; cancel != nil {
		cancel()
	}
	return row, true, nil
}

func (it *windowCancelSequenceIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *windowCancelSequenceIterator) tableIteratorCleanupPending() bool { return false }

func TestWindowIteratorRecoversAcrossRepeatedCancellations(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	host1, cancel1 := context.WithCancel(context.Background())
	host2, cancel2 := context.WithCancel(context.Background())
	source := &windowCancelSequenceIterator{
		rows: rows,
		cancelAt: map[int]context.CancelFunc{1: cancel1, 2: cancel2},
	}
	iterator := &windowTableIterator{inner: source}

	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host1))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok:%t, err:%v); want cancellation", ok, err)
	}
	if source.index != 1 || !iterator.hasPendingRow {
		t.Fatalf("after first cancellation: reads=%d pending=%t; want 1/true", source.index, iterator.hasPendingRow)
	}
	_, ok, err = iterator.Next(NewEvaluationContextWithContext(host1))
	if ok || !errors.Is(err, context.Canceled) || source.index != 1 {
		t.Fatalf("repeated canceled Next = (ok:%t, err:%v), reads=%d; want canceled/1", ok, err, source.index)
	}

	first, ok, err := iterator.Next(NewEvaluationContextWithContext(host2))
	if err != nil || !ok {
		t.Fatalf("resume first row = (ok:%t, err:%v)", ok, err)
	}
	firstID, _ := first.Field("id")
	if firstID.String() != "1" {
		t.Fatalf("first resumed row = %s; want 1", firstID.String())
	}

	_, ok, err = iterator.Next(NewEvaluationContextWithContext(host2))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("second Next = (ok:%t, err:%v); want second cancellation", ok, err)
	}
	if source.index != 2 || !iterator.hasPendingRow {
		t.Fatalf("after second cancellation: reads=%d pending=%t; want 2/true", source.index, iterator.hasPendingRow)
	}

	thirdContext := NewEvaluationContext()
	second, ok, err := iterator.Next(thirdContext)
	if err != nil || !ok {
		t.Fatalf("resume second row = (ok:%t, err:%v)", ok, err)
	}
	secondID, _ := second.Field("id")
	if secondID.String() != "2" {
		t.Fatalf("second resumed row = %s; want 2", secondID.String())
	}
	third, ok, err := iterator.Next(thirdContext)
	if err != nil || !ok {
		t.Fatalf("read third row = (ok:%t, err:%v)", ok, err)
	}
	thirdID, _ := third.Field("id")
	if thirdID.String() != "3" {
		t.Fatalf("third row = %s; want 3", thirdID.String())
	}
	_, ok, err = iterator.Next(thirdContext)
	if err != nil || ok {
		t.Fatalf("terminal Next = (ok:%t, err:%v); want EOF", ok, err)
	}
	if source.index != 3 || source.closeCalls != 1 {
		t.Fatalf("final source state: reads=%d closes=%d; want 3/1", source.index, source.closeCalls)
	}
}


type windowCleanupOnlyEOFIterator struct {
	closeCalls int
	pending bool
	failFirstClose bool
}

func (it *windowCleanupOnlyEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, joinCleanupOnlyError{err: fmt.Errorf("%w: child cleanup remains pending", ErrTableRetainedResourceCleanup)}
}
func (it *windowCleanupOnlyEOFIterator) Close() error {
	it.closeCalls++
	if it.failFirstClose && it.closeCalls == 1 {
		return fmt.Errorf("%w: first child close attempt", ErrTableRetainedResourceCleanup)
	}
	it.pending = false
	return nil
}
func (it *windowCleanupOnlyEOFIterator) tableIteratorCleanupPending() bool { return it.pending }

func TestWindowRetriesCleanupOnlyEOFWithoutPromotingItToTerminalError(t *testing.T) {
	child := &windowCleanupOnlyEOFIterator{pending: true}
	iterator := &windowTableIterator{inner: child}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("Window EOF = (ok:%t, err:%v), want clean EOF after successful cleanup retry", ok, err)
	}
	if child.closeCalls != 1 || child.pending {
		t.Fatalf("child Close calls=%d pending=%t, want one successful cleanup attempt", child.closeCalls, child.pending)
	}
	if iterator.inner != nil {
		t.Fatal("Window retained child after successful cleanup retry")
	}
	if iterator.terminalErr != nil || iterator.closeErr != nil {
		t.Fatalf("Window retained terminal=%v close=%v after successful cleanup retry", iterator.terminalErr, iterator.closeErr)
	}
}


type windowDeferredCleanupEOFIterator struct {
	closeCalls int
	pending bool
}

func (it *windowDeferredCleanupEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, joinCleanupOnlyError{err: tableIteratorDeferredCleanupError{}}
}
func (it *windowDeferredCleanupEOFIterator) Close() error {
	it.closeCalls++
	if it.closeCalls > 1 {
		it.pending = false
	}
	return nil
}
func (it *windowDeferredCleanupEOFIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestWindowDrainsSyntheticNestedEOFDeferral(t *testing.T) {
	child := &windowDeferredCleanupEOFIterator{pending: true}
	iterator := &windowTableIterator{inner: child}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("Window EOF = (ok:%t, err:%v), want clean EOF after draining synthetic deferral", ok, err)
	}
	if child.closeCalls != 2 || child.pending || iterator.inner != nil {
		t.Fatalf("child cleanup: Close calls=%d pending=%t attached=%t; want 2/false/false",
			child.closeCalls, child.pending, iterator.inner != nil)
	}
}

func TestConditionDrainsSyntheticNestedEOFDeferral(t *testing.T) {
	child := &windowDeferredCleanupEOFIterator{pending: true}
	iterator := &conditionTableIterator{inner: child}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("Condition EOF = (ok:%t, err:%v), want clean EOF after draining synthetic deferral", ok, err)
	}
	if child.closeCalls != 2 || child.pending || iterator.inner != nil {
		t.Fatalf("child cleanup: Close calls=%d pending=%t attached=%t; want 2/false/false",
			child.closeCalls, child.pending, iterator.inner != nil)
	}
	if iterator.terminalErr != nil || iterator.closeErr != nil || iterator.pendingChildErr != nil {
		t.Fatalf("Condition retained terminal=%v close=%v pending=%v after successful retry",
			iterator.terminalErr, iterator.closeErr, iterator.pendingChildErr)
	}
}

func TestLastNDrainsSyntheticNestedEOFDeferral(t *testing.T) {
	child := &windowDeferredCleanupEOFIterator{pending: true}
	iterator := &lastNTableIterator{inner: child, count: 1}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("LastN EOF = (ok:%t, err:%v), want clean EOF after draining synthetic deferral", ok, err)
	}
	if child.closeCalls != 2 || child.pending || iterator.inner != nil {
		t.Fatalf("child cleanup: Close calls=%d pending=%t attached=%t; want 2/false/false",
			child.closeCalls, child.pending, iterator.inner != nil)
	}
	if iterator.terminalErr != nil || iterator.closeErr != nil || iterator.pendingChildErr != nil {
		t.Fatalf("LastN retained terminal=%v close=%v pending=%v after successful retry",
			iterator.terminalErr, iterator.closeErr, iterator.pendingChildErr)
	}
}

func TestWindowRetainsCleanupOnlyEOFUntilExplicitCloseRetrySucceeds(t *testing.T) {
	child := &windowCleanupOnlyEOFIterator{pending: true, failFirstClose: true}
	iterator := &windowTableIterator{inner: child}

	_, ok, err := iterator.Next(NewEvaluationContext())
	var cleanupOnly joinCleanupOnlyError
	if ok || !errors.As(err, &cleanupOnly) {
		t.Fatalf("Window EOF = (ok:%t, err:%v), want cleanup-only diagnostic", ok, err)
	}
	if child.closeCalls != 1 || !child.pending || iterator.inner == nil {
		t.Fatalf("after deferred close: calls=%d pending=%t childAttached=%t; want 1/true/true", child.closeCalls, child.pending, iterator.inner != nil)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("explicit Window Close retry = %v, want success", err)
	}
	if child.closeCalls != 2 || child.pending || iterator.inner != nil {
		t.Fatalf("after successful retry: calls=%d pending=%t childAttached=%t; want 2/false/false", child.closeCalls, child.pending, iterator.inner != nil)
	}
	if iterator.terminalErr != nil || iterator.closeErr != nil || iterator.pendingChildErr != nil {
		t.Fatalf("Window retained terminal=%v close=%v pending=%v after successful retry", iterator.terminalErr, iterator.closeErr, iterator.pendingChildErr)
	}
}
