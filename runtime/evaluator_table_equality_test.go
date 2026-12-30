package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unsafe"
)

func TestTableEqualityResumesAfterIteratorFactoryFailure(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}

	factoryErr := errors.New("temporary iterator initialization failure")
	factoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		if factoryCalls == 1 {
			return nil, factoryErr
		}
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	right, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	context := NewEvaluationContext()

	equal, err := state.Next(context)
	if !errors.Is(err, factoryErr) {
		t.Fatalf("first equality attempt error = %v, want %v", err, factoryErr)
	}
	if equal {
		t.Fatal("failed equality attempt unexpectedly returned equal")
	}

	equal, err = state.Next(context)
	if err != nil {
		t.Fatalf("resumed equality attempt: %v", err)
	}
	if !equal {
		t.Fatal("resumed equality attempt = false, want true")
	}
	if factoryCalls != 2 {
		t.Fatalf("left iterator factory calls = %d, want 2", factoryCalls)
	}
}

type equalityCloseTrackingIterator struct {
	rows     []Value
	index    int
	closed   bool
	closeErr error
}

func (it *equalityCloseTrackingIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *equalityCloseTrackingIterator) Close() error {
	it.closed = true
	it.rows = nil
	return it.closeErr
}

func (it *equalityCloseTrackingIterator) tableIteratorCleanupPending() bool { return false }

func TestTableEqualityClosesFirstIteratorWhenSecondFactoryFails(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}

	factoryErr := errors.New("temporary right iterator initialization failure")
	leftCloseErr := errors.New("left iterator cleanup failed")
	var firstAttempt *equalityCloseTrackingIterator
	leftCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftCalls++
		iterator := &equalityCloseTrackingIterator{rows: []Value{row}, closeErr: leftCloseErr}
		if leftCalls == 1 {
			firstAttempt = iterator
		}
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	rightCalls := 0
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightCalls++
		if rightCalls == 1 {
			return nil, factoryErr
		}
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	context := NewEvaluationContext()
	if _, err := state.Next(context); !errors.Is(err, factoryErr) || !errors.Is(err, leftCloseErr) {
		t.Fatalf("first equality attempt error = %v, want factory and iterator close errors", err)
	}
	if firstAttempt == nil || !firstAttempt.closed {
		t.Fatal("left iterator was not closed after right iterator initialization failed")
	}

	equal, err := state.Next(context)
	if equal || !errors.Is(err, leftCloseErr) {
		t.Fatalf("resumed equality attempt = (%t, %v), want cleanup failure retained from first attempt", equal, err)
	}
	if leftCalls != 2 || rightCalls != 2 {
		t.Fatalf("iterator factory calls = left %d, right %d; want 2 each", leftCalls, rightCalls)
	}
	if _, repeatedErr := state.Next(context); repeatedErr != state.terminalErr || !errors.Is(repeatedErr, leftCloseErr) {
		t.Fatalf("repeated equality attempt error = %v, want stable cleanup error %v", repeatedErr, state.terminalErr)
	}
}

type equalityCancelOnReadIterator struct {
	row       Value
	cancel    context.CancelFunc
	delivered bool
	closed    bool
}

func (it *equalityCancelOnReadIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	if it.cancel != nil {
		it.cancel()
	}
	return it.row, true, nil
}

func (it *equalityCancelOnReadIterator) Close() error {
	it.closed = true
	return nil
}

func (it *equalityCancelOnReadIterator) tableIteratorCleanupPending() bool { return false }

func TestValuesEqualWithContextClosesTableIteratorsAfterCancellation(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	leftIterator := &equalityCancelOnReadIterator{row: row, cancel: cancel}
	rightIterator := &equalityCancelOnReadIterator{row: row}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithContext(host)
	if equal, err := valuesEqualWithContext(TableValue(left), TableValue(right), ctx); !errors.Is(err, context.Canceled) || equal {
		t.Fatalf("equality = (%t, %v), want cancellation", equal, err)
	}
	if !leftIterator.closed || !rightIterator.closed {
		t.Fatalf("iterator close state: left=%t right=%t, want both closed", leftIterator.closed, rightIterator.closed)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after one-shot equality cancellation = %d, want 0", got)
	}
}

func TestTableEqualityReleasesTemporarySchemaIndexBudget(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	left, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContext()
	equal, err := valuesEqualWithContext(TableValue(left), TableValue(right), ctx)
	if err != nil || !equal {
		t.Fatalf("equality = (%t, %v), want equal", equal, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after table equality = %d, want 0", got)
	}
}

type equalityRetryNextIterator struct {
	rows      []Value
	index     int
	nextCalls int
	firstErr  error
	closed    bool
}

func (it *equalityRetryNextIterator) Next(context *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.firstErr != nil {
		err := it.firstErr
		it.firstErr = nil
		return Value{}, false, err
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *equalityRetryNextIterator) Close() error {
	it.closed = true
	return nil
}

func (it *equalityRetryNextIterator) tableIteratorCleanupPending() bool { return false }

func TestTableEqualityPreservesLeftRowWhenRightIteratorNextFails(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(7)})
	if err != nil {
		t.Fatal(err)
	}
	rightReadErr := fmt.Errorf("temporary right iterator read failure: %w", ErrEvaluationWorkLimit)
	leftIterator := &equalityRetryNextIterator{rows: []Value{row}}
	rightIterator := &equalityRetryNextIterator{rows: []Value{row}, firstErr: rightReadErr}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	ctx := NewEvaluationContext()
	if equal, err := state.Next(ctx); equal || !errors.Is(err, rightReadErr) {
		t.Fatalf("first equality attempt = (%t, %v), want right iterator read error", equal, err)
	}
	if leftIterator.nextCalls != 1 || rightIterator.nextCalls != 1 {
		t.Fatalf("first read counts = left %d right %d, want 1 each", leftIterator.nextCalls, rightIterator.nextCalls)
	}

	equal, err := state.Next(ctx)
	if err != nil || !equal {
		t.Fatalf("resumed equality = (%t, %v), want (true, nil)", equal, err)
	}
	if leftIterator.nextCalls != 2 || rightIterator.nextCalls != 3 {
		t.Fatalf("final read counts = left %d right %d, want 2 and 3 (buffered left row must not be reread)", leftIterator.nextCalls, rightIterator.nextCalls)
	}
	if !leftIterator.closed || !rightIterator.closed {
		t.Fatalf("iterator close state: left=%t right=%t, want both closed", leftIterator.closed, rightIterator.closed)
	}
}

func TestValuesEqualWithContextPropagatesIteratorCloseErrors(t *testing.T) {
	leftCloseErr := errors.New("left table iterator close failed")
	rightCloseErr := errors.New("right table iterator close failed")
	leftRow, err := RecordValue(RecordField{Name: "value", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	rightRow, err := RecordValue(RecordField{Name: "value", Value: NumberFromInt64(2)})
	if err != nil {
		t.Fatal(err)
	}

	leftIterator := &equalityCloseTrackingIterator{rows: []Value{leftRow}, closeErr: leftCloseErr}
	rightIterator := &equalityCloseTrackingIterator{rows: []Value{rightRow}, closeErr: rightCloseErr}
	left, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	equal, err := valuesEqualWithContext(TableValue(left), TableValue(right), NewEvaluationContext())
	if equal {
		t.Fatal("different table rows unexpectedly compared equal")
	}
	if !errors.Is(err, leftCloseErr) || !errors.Is(err, rightCloseErr) {
		t.Fatalf("equality error = %v, want both iterator close errors", err)
	}
	if !leftIterator.closed || !rightIterator.closed {
		t.Fatalf("iterators closed: left=%t right=%t, want both", leftIterator.closed, rightIterator.closed)
	}
}

type equalityCancelOnFirstRowIterator struct {
	row       Value
	cancel    context.CancelFunc
	delivered bool
	closed    bool
}

func (it *equalityCancelOnFirstRowIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	it.cancel()
	return it.row, true, nil
}

func (it *equalityCancelOnFirstRowIterator) Close() error {
	it.closed = true
	return nil
}

func (it *equalityCancelOnFirstRowIterator) tableIteratorCleanupPending() bool { return false }

type equalityContextAwareIterator struct {
	row       Value
	delivered bool
	nextCalls int
	closed    bool
}

func (it *equalityContextAwareIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	return it.row, true, nil
}

func (it *equalityContextAwareIterator) Close() error {
	it.closed = true
	return nil
}

func (it *equalityContextAwareIterator) tableIteratorCleanupPending() bool { return false }

func TestTableEqualityPreservesLeftRowWhenRightReadObservesCancellation(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(11)})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &equalityCancelOnFirstRowIterator{row: row, cancel: cancel}
	rightIterator := &equalityContextAwareIterator{row: row}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	if equal, err := state.Next(NewEvaluationContextWithContext(host)); equal || !errors.Is(err, context.Canceled) {
		t.Fatalf("first equality attempt = (%t, %v), want cancellation", equal, err)
	}
	if leftIterator.delivered != true || rightIterator.delivered {
		t.Fatalf("read state after cancellation: left delivered=%t right delivered=%t, want only left buffered", leftIterator.delivered, rightIterator.delivered)
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("resumed equality = (%t, %v), want (true, nil)", equal, err)
	}
	if rightIterator.nextCalls != 2 {
		t.Fatalf("right iterator Next calls = %d, want 2 (row and EOF; canceled attempt is rejected by the validating wrapper)", rightIterator.nextCalls)
	}
	if !leftIterator.closed || !rightIterator.closed {
		t.Fatalf("iterator close state: left=%t right=%t, want both closed", leftIterator.closed, rightIterator.closed)
	}
}

func TestTableEqualityRetainsLeftCursorWhenRightFactoryCleanupNeedsRetry(t *testing.T) {
	factoryErr := errors.New("right iterator factory failed")
	closeErr := errors.New("left iterator cleanup pending")
	leftCalls, rightCalls := 0, 0
	leftIterator := &retryableEqualityCloseIterator{closeErr: closeErr}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftCalls++
		if leftCalls == 1 {
			return leftIterator, nil
		}
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightCalls++
		if rightCalls == 1 {
			return nil, factoryErr
		}
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	ctx := NewEvaluationContext()
	if equal, err := state.Next(ctx); equal || !errors.Is(err, factoryErr) || !errors.Is(err, closeErr) {
		t.Fatalf("first Next = (%t, %v), want factory and cleanup errors", equal, err)
	}
	if len(state.pending) != 1 {
		t.Fatal("retryable left iterator was not retained by the equality pair")
	}
	retained, ok := state.pending[0].leftTableIterator.(*validatingTableIterator)
	if !ok || retained.inner != leftIterator || !retained.tableIteratorCleanupPending() {
		t.Fatalf("retryable left iterator was not retained by the equality pair: %T", state.pending[0].leftTableIterator)
	}
	if leftIterator.calls != 1 || !leftIterator.pending {
		t.Fatalf("left cleanup state = (%d, %t), want one pending close", leftIterator.calls, leftIterator.pending)
	}

	// The next call retries cleanup before returning the terminal diagnostic.
	// A failed factory plus failed cleanup ends this comparison; reopening either
	// factory would silently restart work after the caller received an error.
	if equal, err := state.Next(ctx); equal || !errors.Is(err, closeErr) {
		t.Fatalf("resumed Next = (%t, %v), want sticky cleanup diagnostic", equal, err)
	}
	if leftIterator.calls != 2 || leftIterator.pending {
		t.Fatalf("left cleanup retry state = (%d, %t), want completed on second close", leftIterator.calls, leftIterator.pending)
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("factory calls after cleanup retry = (%d,%d), want no reopen (1,1)", leftCalls, rightCalls)
	}

	// A terminal retry is stable and must not reopen either cursor.
	if equal, err := state.Next(ctx); equal || !errors.Is(err, closeErr) {
		t.Fatalf("repeated Next = (%t, %v), want stable cleanup error", equal, err)
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("terminal Next reopened iterators: (%d,%d)", leftCalls, rightCalls)
	}
	if state.hasPendingCleanup() {
		t.Fatal("completed cleanup retained equality-owned resources")
	}
}


func TestTableEqualityRetainsLeftCursorAcrossRepeatedFactoryCleanupFailures(t *testing.T) {
	factoryErr := errors.New("right iterator factory failed after repeated cleanup retries")
	closeErr := errors.New("left iterator cleanup remains pending across retries")
	leftCalls, rightCalls := 0, 0
	leftIterator := &retryableEqualityCloseIterator{
		closeErr: closeErr, closeFailuresRemaining: 2,
	}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftCalls++
		if leftCalls == 1 {
			return leftIterator, nil
		}
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightCalls++
		if rightCalls == 1 {
			return nil, factoryErr
		}
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	ctx := NewEvaluationContext()
	if equal, err := state.Next(ctx); equal || !errors.Is(err, factoryErr) || !errors.Is(err, closeErr) {
		t.Fatalf("first Next = (%t, %v), want factory and cleanup errors", equal, err)
	}
	if leftIterator.calls != 1 || !leftIterator.pending {
		t.Fatalf("first cleanup state = (%d,%t), want one pending close", leftIterator.calls, leftIterator.pending)
	}

	if equal, err := state.Next(ctx); equal || !errors.Is(err, closeErr) {
		t.Fatalf("second Next = (%t, %v), want second pending cleanup error", equal, err)
	}
	if leftIterator.calls != 2 || !leftIterator.pending || leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("second attempt state: cleanup=(%d,%t), factories=(%d,%d), want pending and no reopen",
			leftIterator.calls, leftIterator.pending, leftCalls, rightCalls)
	}

	if equal, err := state.Next(ctx); equal || !errors.Is(err, closeErr) {
		t.Fatalf("recovered Next = (%t, %v), want sticky cleanup diagnostic", equal, err)
	}
	if leftIterator.calls != 3 || leftIterator.pending || leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("recovered state: cleanup=(%d,%t), factories=(%d,%d), want completed cleanup without reopening",
			leftIterator.calls, leftIterator.pending, leftCalls, rightCalls)
	}
	if state.hasPendingCleanup() {
		t.Fatal("completed cleanup retained equality-owned resources")
	}

	if equal, err := state.Next(ctx); equal || !errors.Is(err, closeErr) {
		t.Fatalf("terminal Next = (%t, %v), want stable cleanup diagnostic", equal, err)
	}
	if leftCalls != 1 || rightCalls != 1 || leftIterator.calls != 3 {
		t.Fatalf("terminal Next replayed work: factories=(%d,%d), cleanup=%d", leftCalls, rightCalls, leftIterator.calls)
	}
}

// P10-2048: cancellation may leave a resumable equality state owning nested
// table cursors. If the caller abandons the comparison instead of retrying,
// Close must release every cursor and the retained frame budget exactly once.
func TestValueEqualityCloseAbandonsCanceledNestedTableComparison(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(19)})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &equalityCancelOnFirstRowIterator{row: row, cancel: cancel}
	rightIterator := &equalityContextAwareIterator{row: row}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	ctx := NewEvaluationContextWithContext(host)
	if equal, err := state.Next(ctx); equal || !errors.Is(err, context.Canceled) {
		t.Fatalf("first equality attempt = (%t, %v), want cancellation", equal, err)
	}
	// The canceled attempt must keep the cursors and the comparison state
	// resumable; the byte charge is model-dependent, so only the ownership
	// transition that Close must reverse is asserted here.
	if leftIterator.closed || rightIterator.closed {
		t.Fatal("canceled resumable comparison closed its cursors before caller abandonment")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("canceled comparison charge = %d, want the frame token to own nothing after the root frame settles", got)
	}

	if err := state.Close(); err != nil {
		t.Fatalf("Close abandoned comparison: %v", err)
	}
	if !leftIterator.closed || !rightIterator.closed {
		t.Fatalf("abandoned cursors closed: left=%t right=%t, want both closed",
			leftIterator.closed, rightIterator.closed)
	}
	if state.pending != nil || state.pendingReservation != nil {
		t.Fatal("Close retained equality frames or reservation after abandoning comparison")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after abandoned comparison cleanup = %d, want 0", got)
	}

	if err := state.Close(); err != nil {
		t.Fatalf("repeated Close = %v, want idempotent success", err)
	}
	if leftIterator.closed != true || rightIterator.closed != true {
		t.Fatal("repeated Close changed completed cursor state")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated Close = %d, want 0", got)
	}
}

// P10-2049: exercise the abandonment path when the Table cursor is owned by
// a deeper frame beneath one or more List equality frames.
func TestValueEqualityCloseAbandonsListTableListNesting(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(29)})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &equalityCancelOnFirstRowIterator{row: row, cancel: cancel}
	rightIterator := &equalityContextAwareIterator{row: row}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// The nested list forces the Table iterators to be owned by a child
	// equality frame rather than the root comparison frame.
	left := ListValue(ListValue(TableValue(leftTable)))
	right := ListValue(ListValue(TableValue(rightTable)))
	state := newValueEqualityState(left, right)
	ctx := NewEvaluationContextWithContext(host)

	if equal, err := state.Next(ctx); equal || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (%t, %v), want cancellation", equal, err)
	}
	if leftIterator.closed || rightIterator.closed {
		t.Fatal("nested Table cursors were closed before the owner abandoned the comparison")
	}
	if len(state.pending) < 3 {
		t.Fatalf("pending equality depth = %d, want root, nested List, and Table frames", len(state.pending))
	}
	if state.pendingReservation == nil || state.pendingReservation.Bytes() == 0 {
		t.Fatal("nested comparison did not retain its frame reservation")
	}

	if err := state.Close(); err != nil {
		t.Fatalf("Close nested comparison: %v", err)
	}
	if !leftIterator.closed || !rightIterator.closed {
		t.Fatalf("nested cursor close state: left=%t right=%t, want both closed",
			leftIterator.closed, rightIterator.closed)
	}
	if state.pending != nil || state.pendingReservation != nil {
		t.Fatal("Close retained nested equality frames or reservation")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after nested abandonment = %d, want 0", got)
	}
	if err := state.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated nested Close = %d, want 0", got)
	}
}

// P10-2050: generated List values can own the Table values whose cursors are
// retained by a suspended equality child frame. Abandoning that comparison
// must release the Table cursors without re-running either List producer.
func TestValueEqualityCloseAbandonsGeneratedListTableNesting(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(41)})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &equalityCancelOnFirstRowIterator{row: row, cancel: cancel}
	rightIterator := &equalityContextAwareIterator{row: row}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	leftCalls, rightCalls := 0, 0
	leftGenerator := &listGeneratorData{}
	leftGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftCalls++
		if index != 0 {
			return Value{}, false, nil
		}
		return TableValue(leftTable), true, nil
	}
	rightGenerator := &listGeneratorData{}
	rightGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		rightCalls++
		if index != 0 {
			return Value{}, false, nil
		}
		return TableValue(rightTable), true, nil
	}
	left := Value{kind: KindList, listGenerator: leftGenerator}
	right := Value{kind: KindList, listGenerator: rightGenerator}
	state := newValueEqualityState(left, right)
	ctx := NewEvaluationContextWithContext(host)

	if equal, err := state.Next(ctx); equal || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (%t, %v), want cancellation", equal, err)
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("generator calls after cancellation: left=%d right=%d, want 1 each", leftCalls, rightCalls)
	}
	if leftIterator.closed || rightIterator.closed {
		t.Fatal("generated Table cursors closed before equality owner abandoned the comparison")
	}
	if len(state.pending) < 2 {
		t.Fatalf("pending equality depth = %d, want generated List frame and Table child frame", len(state.pending))
	}

	if err := state.Close(); err != nil {
		t.Fatalf("Close generated List/Table comparison: %v", err)
	}
	if !leftIterator.closed || !rightIterator.closed {
		t.Fatalf("generated Table cursor close state: left=%t right=%t, want both closed",
			leftIterator.closed, rightIterator.closed)
	}
	if state.pending != nil || state.pendingReservation != nil {
		t.Fatal("Close retained generated List equality frames or reservation")
	}
	// Each List generator owns a one-slot item cache charged to the consumer
	// context by growBudgetedValueSlice. Those caches belong to the input
	// Values, not to the comparison, so abandoning the comparison must release
	// everything except them.
	generatorCacheBytes := 2 * int64(unsafe.Sizeof(Value{}))
	if got := ctx.BytesConsumed(); got != generatorCacheBytes {
		t.Fatalf("bytes after generated List/Table abandonment = %d, want generator caches only (%d)",
			got, generatorCacheBytes)
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("Close re-ran List producers: left=%d right=%d, want 1 each", leftCalls, rightCalls)
	}
	if err := state.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != generatorCacheBytes {
		t.Fatalf("bytes after repeated generated List Close = %d, want generator caches only (%d)",
			got, generatorCacheBytes)
	}
}

// P10-2053: Equality cleanup must contain a child Close panic, continue
// closing its sibling cursor, and preserve only resources that still report
// pending cleanup.
type equalityPanicCloseIterator struct {
	calls      int
	pending    bool
	panicFirst bool
	closeErr   error
}

func (it *equalityPanicCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *equalityPanicCloseIterator) Close() error {
	it.calls++
	if it.panicFirst && it.calls == 1 {
		panic("equality child close panic")
	}
	if it.pending {
		it.pending = false
	}
	return it.closeErr
}

func (it *equalityPanicCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// This snapshot is deliberately separate from the ordinary cleanup probe: it
// reports state already held by the test iterator and is safe after Close panics.
func (it *equalityPanicCloseIterator) tableIteratorCleanupPendingAfterClosePanic() bool {
	return it.pending
}

func TestValueEqualityCloseContainsPanicAndContinuesSiblingCleanup(t *testing.T) {
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatal(err)
	}
	left := &equalityPanicCloseIterator{panicFirst: true}
	rightErr := errors.New("right equality cursor close diagnostic")
	right := &equalityPanicCloseIterator{closeErr: rightErr}
	state := &valueEqualityState{
		pending:            []valueEqualityPair{{leftTableIterator: left, rightTableIterator: right}},
		pendingReservation: reservation,
	}

	closeErr := state.Close()
	if closeErr == nil || !strings.Contains(closeErr.Error(), "equality child close panic") {
		t.Fatalf("Close error = %v, want contained child panic", closeErr)
	}
	if !errors.Is(closeErr, rightErr) {
		t.Fatalf("Close error = %v, want sibling cleanup diagnostic", closeErr)
	}
	if left.calls != 1 || right.calls != 1 {
		t.Fatalf("child Close calls: left=%d right=%d, want one each", left.calls, right.calls)
	}
	if len(state.pending) != 0 || state.pendingReservation != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("completed cleanup retained state: frames=%d reservation=%p bytes=%d", len(state.pending), state.pendingReservation, ctx.BytesConsumed())
	}
	if err := state.Close(); err != nil {
		t.Fatalf("repeated Close = %v, want nil", err)
	}
	if left.calls != 1 || right.calls != 1 {
		t.Fatalf("repeated Close replayed child cleanup: left=%d right=%d", left.calls, right.calls)
	}
}

func TestValueEqualityCloseRetriesPanicWithPendingChildOwnership(t *testing.T) {
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatal(err)
	}
	left := &equalityPanicCloseIterator{panicFirst: true, pending: true}
	right := &equalityPanicCloseIterator{}
	state := &valueEqualityState{
		pending:            []valueEqualityPair{{leftTableIterator: left, rightTableIterator: right}},
		pendingReservation: reservation,
	}

	firstErr := state.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "equality child close panic") {
		t.Fatalf("first Close = %v, want contained child panic", firstErr)
	}
	if left.calls != 1 || right.calls != 1 {
		t.Fatalf("first cleanup calls: left=%d right=%d, want one each", left.calls, right.calls)
	}
	var retainedLeft, retainedRight TableRowIterator
	if len(state.pending) > 0 {
		retainedLeft = state.pending[0].leftTableIterator
		retainedRight = state.pending[0].rightTableIterator
	}
	if len(state.pending) != 1 || retainedLeft == nil || retainedRight != nil {
		t.Fatalf(
			"first Close retained unexpected child ownership: frames=%d left=%T right=%T leftCalls=%d rightCalls=%d leftPending=%t reservation=%p bytes=%d; want only pending left child",
			len(state.pending), retainedLeft, retainedRight, left.calls, right.calls,
			left.pending, state.pendingReservation, ctx.BytesConsumed(),
		)
	}
	if state.pendingReservation != reservation || ctx.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatal("first Close released reservation while child cleanup remained pending")
	}

	if err := state.Close(); err != nil {
		t.Fatalf("retry Close = %v, want successful cleanup", err)
	}
	if left.calls != 2 || right.calls != 1 {
		t.Fatalf("retry cleanup calls: left=%d right=%d, want 2 and 1", left.calls, right.calls)
	}
	if len(state.pending) != 0 || state.pendingReservation != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("retry retained state: frames=%d reservation=%p bytes=%d", len(state.pending), state.pendingReservation, ctx.BytesConsumed())
	}
}

// P10-2054: the non-resumable equality helper must preserve the comparison
// failure together with independent cleanup failures from both table cursors.
type equalityReadAndCloseFailureIterator struct {
	nextErr    error
	closeErr   error
	nextCalls  int
	closeCalls int
}

func (it *equalityReadAndCloseFailureIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *equalityReadAndCloseFailureIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *equalityReadAndCloseFailureIterator) tableIteratorCleanupPending() bool { return false }

func TestValuesEqualWithContextPreservesReadAndBothCleanupFailures(t *testing.T) {
	readErr := errors.New("left equality table read failed")
	leftCloseErr := errors.New("left equality table cleanup failed")
	rightCloseErr := errors.New("right equality table cleanup failed")
	leftIterator := &equalityReadAndCloseFailureIterator{nextErr: readErr, closeErr: leftCloseErr}
	rightIterator := &equalityReadAndCloseFailureIterator{closeErr: rightCloseErr}

	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContext()
	equal, gotErr := valuesEqualWithContext(TableValue(left), TableValue(right), ctx)
	if equal {
		t.Fatal("equality returned true after a table read failure")
	}
	for _, want := range []error{readErr, leftCloseErr, rightCloseErr} {
		if !errors.Is(gotErr, want) {
			t.Errorf("equality error %v does not preserve cause %v", gotErr, want)
		}
	}
	if leftIterator.nextCalls != 1 || leftIterator.closeCalls != 1 {
		t.Errorf("left iterator calls: Next=%d Close=%d, want 1 each", leftIterator.nextCalls, leftIterator.closeCalls)
	}
	if rightIterator.nextCalls != 0 || rightIterator.closeCalls != 1 {
		t.Errorf("right iterator calls: Next=%d Close=%d, want Next=0 Close=1", rightIterator.nextCalls, rightIterator.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Errorf("retained bytes after non-resumable equality failure = %d, want 0", got)
	}
}
