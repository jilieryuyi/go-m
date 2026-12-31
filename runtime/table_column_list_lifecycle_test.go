package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestTableColumnListTransientFailureRetriesOnlyAfterSuccessfulClose(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	var opened []*lifecycleTestIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		iterator := &lifecycleTestIterator{rows: []Value{row}}
		opened = append(opened, iterator)
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	state := &tableColumnListState{table: table, column: "id"}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := state.next(NewEvaluationContextWithContext(cancelled), 0); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled next = (ok=%t, err=%v), want context cancellation", ok, err)
	}
	if state.closed { t.Fatal("successful cleanup after cancellation must remain retryable") }
	if len(opened) != 0 {
		t.Fatalf("pre-canceled traversal opened source %d times, want zero", len(opened))
	}

	value, ok, err := state.next(NewEvaluationContext(), 0)
	if err != nil || !ok || value.String() != "7" {
		t.Fatalf("retry = (value=%s, ok=%t, err=%v), want 7", value.String(), ok, err)
	}
	if len(opened) != 1 { t.Fatalf("source opened %d times, want one successful open after pre-cancel", len(opened)) }
	if _, ok, err := state.next(NewEvaluationContext(), 1); ok || err != nil {
		t.Fatalf("EOF = (ok=%t, err=%v), want clean exhaustion", ok, err)
	}
	if len(opened) != 1 { t.Fatalf("source opened %d times, want exactly one", len(opened)) }
	if opened[0].closeCalls != 1 { t.Fatalf("retry source close calls = %d, want 1", opened[0].closeCalls) }
}

func TestTableColumnListCloseFailureMakesAdapterTerminal(t *testing.T) {
	closeErr := errors.New("column source close failed")
	host, cancel := context.WithCancel(context.Background())
	iterator := &cancelDuringColumnReadIterator{cancel: cancel, closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	state := &tableColumnListState{table: table, column: "id"}

	_, ok, err := state.next(NewEvaluationContextWithContext(host), 0)
	if ok || !errors.Is(err, context.Canceled) || !errors.Is(err, closeErr) {
		t.Fatalf("canceled during source read = (ok=%t, err=%v), want cancellation and close errors", ok, err)
	}
	if !state.closed { t.Fatal("close failure must make the adapter terminal") }
	_, ok, err = state.next(NewEvaluationContext(), 0)
	if ok || !errors.Is(err, context.Canceled) || !errors.Is(err, closeErr) {
		t.Fatalf("next after terminal failure = (ok=%t, err=%v), want retained cancellation and close errors", ok, err)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("terminal adapter source close calls = %d, want exactly one", iterator.closeCalls)
	}
	canceled, cancelAgain := context.WithCancel(context.Background())
	cancelAgain()
	_, ok, err = state.next(NewEvaluationContextWithContext(canceled), 0)
	if ok || !errors.Is(err, context.Canceled) || !errors.Is(err, closeErr) {
		t.Fatalf("terminal read with canceled caller = (ok=%t, err=%v), want stable terminal cause", ok, err)
	}
}

func TestTableColumnListSurfacesCloseFailureAtEOF(t *testing.T) {
	closeErr := errors.New("column EOF close failed")
	inner := &lifecycleTestIterator{closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	state := &tableColumnListState{table: table, column: "id"}
	_, ok, err := state.next(NewEvaluationContext(), 0)
	if ok || !errors.Is(err, closeErr) { t.Fatalf("EOF = (ok=%t, err=%v), want close error", ok, err) }
	if !state.closed { t.Fatal("EOF close failure must make the adapter terminal") }
	_, ok, err = state.next(NewEvaluationContext(), 0)
	if ok || !errors.Is(err, closeErr) {
		t.Fatalf("next after EOF close failure = (ok=%t, err=%v), want retained close error", ok, err)
	}
	if inner.closeCalls != 1 { t.Fatalf("source close calls = %d, want 1", inner.closeCalls) }
}

func closeCounts(iterators []*lifecycleTestIterator) []int {
	counts := make([]int, len(iterators))
	for i, iterator := range iterators { counts[i] = iterator.closeCalls }
	return counts
}

type terminalColumnReadIterator struct {
	readErr error
	closeErr error
	closeCalls int
}
func (it *terminalColumnReadIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.readErr
}
func (it *terminalColumnReadIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// This double owns nothing beyond its two error values, so Close always
// completes the cleanup it has to do; closeErr is a historical diagnostic.
func (*terminalColumnReadIterator) tableIteratorCleanupPending() bool { return false }

func TestTableColumnListRetainsPermanentReadError(t *testing.T) {
	readErr := errors.New("permanent column read failure")
	closeErr := errors.New("column cleanup failure")
	iterator := &terminalColumnReadIterator{readErr: readErr, closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	column, err := table.ColumnValues("id")
	if err != nil { t.Fatal(err) }

	for attempt := 0; attempt < 2; attempt++ {
		_, nextErr := column.ListItem(NewEvaluationContext(), 0)
		if !errors.Is(nextErr, readErr) || !errors.Is(nextErr, closeErr) {
			t.Fatalf("attempt %d error = %v, want both read and close failures", attempt+1, nextErr)
		}
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("source close calls = %d, want exactly one", iterator.closeCalls)
	}
}

func TestTableColumnListDoesNotOpenSourceForPreCanceledContext(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(17)})
	opens := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil { t.Fatal(err) }
	column, err := table.ColumnValues("id")
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := column.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled read error = %v, want context.Canceled", err)
	}
	if opens != 0 {
		t.Fatalf("source factory calls after pre-canceled read = %d, want 0", opens)
	}

	value, err := column.ListItem(NewEvaluationContext(), 0)
	if err != nil || value.String() != "17" {
		t.Fatalf("healthy retry = (%v, %v), want 17", value, err)
	}
	if opens != 1 {
		t.Fatalf("source factory calls after retry = %d, want 1", opens)
	}
}


type cancelDuringColumnReadIterator struct {
	cancel context.CancelFunc
	closeErr error
	closeCalls int
}
func (it *cancelDuringColumnReadIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.cancel()
	return Value{}, false, context.Canceled
}
func (it *cancelDuringColumnReadIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *cancelDuringColumnReadIterator) tableIteratorCleanupPending() bool { return false }


func TestTableColumnListCleanEOFRemainsEOFForCanceledCaller(t *testing.T) {
	iterator := &lifecycleTestIterator{}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	state := &tableColumnListState{table: table, column: "id"}
	if _, ok, err := state.next(NewEvaluationContext(), 0); ok || err != nil {
		t.Fatalf("initial EOF = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := state.next(NewEvaluationContextWithContext(canceled), 0); ok || err != nil {
		t.Fatalf("EOF with canceled caller = (ok=%t, err=%v), want stable clean EOF", ok, err)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("source close calls = %d, want exactly one", iterator.closeCalls)
	}
}


type retryPendingColumnListCloseIterator struct {
	closeCalls int
	closeErr error
	pending bool
}

func (*retryPendingColumnListCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *retryPendingColumnListCloseIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		it.pending = true
		return it.closeErr
	}
	it.pending = false
	return nil
}

func (it *retryPendingColumnListCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-3270: a table-column list adapter must retain a child whose Close failed
// while cleanup is still pending, and retry that cleanup on a later list read.
func TestTableColumnListRetriesChildCloseWhileCleanupPending(t *testing.T) {
	closeErr := errors.New("column child cleanup pending")
	iterator := &retryPendingColumnListCloseIterator{closeErr: closeErr}
	state := &tableColumnListState{column: "id", iterator: iterator}

	if _, ok, err := state.next(NewEvaluationContext(), 0); ok || !errors.Is(err, closeErr) {
		t.Fatalf("first EOF=(ok=%t, err=%v), want pending child close error", ok, err)
	}
	if state.iterator != iterator || !state.closed || !iterator.pending {
		t.Fatal("adapter discarded child while its cleanup remained pending")
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("first child Close calls=%d, want 1", iterator.closeCalls)
	}

	if _, ok, err := state.next(NewEvaluationContext(), 0); ok || !errors.Is(err, closeErr) {
		t.Fatalf("terminal retry=(ok=%t, err=%v), want stable original close diagnostic", ok, err)
	}
	if state.iterator != nil || iterator.pending {
		t.Fatal("successful cleanup retry retained child ownership")
	}
	if iterator.closeCalls != 2 {
		t.Fatalf("child Close calls=%d, want 2", iterator.closeCalls)
	}
}


type transientReadPendingCloseColumnIterator struct {
	nextCalls int
	closeCalls int
	closeErr error
	pending bool
}

func (it *transientReadPendingCloseColumnIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, fmt.Errorf("transient column read: %w", ErrEvaluationRowLimit)
}

func (it *transientReadPendingCloseColumnIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		it.pending = true
		return it.closeErr
	}
	it.pending = false
	return nil
}

func (it *transientReadPendingCloseColumnIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-3271: a transient read must not resume on a child whose failed Close
// still owns pending cleanup. The terminal retry may only retry Close.
func TestTableColumnListDoesNotResumeReadWhileChildCleanupPending(t *testing.T) {
	closeErr := errors.New("column iterator cleanup pending after transient read")
	iterator := &transientReadPendingCloseColumnIterator{closeErr: closeErr}
	state := &tableColumnListState{column: "id", iterator: iterator}

	_, ok, firstErr := state.next(NewEvaluationContext(), 0)
	if ok || !errors.Is(firstErr, ErrEvaluationRowLimit) || !errors.Is(firstErr, closeErr) {
		t.Fatalf("first read=(ok=%t, err=%v), want transient read and pending cleanup errors", ok, firstErr)
	}
	if !state.closed || state.iterator != iterator || iterator.nextCalls != 1 || iterator.closeCalls != 1 {
		t.Fatalf("after first read: closed=%t child-retained=%t next=%d close=%d",
			state.closed, state.iterator == iterator, iterator.nextCalls, iterator.closeCalls)
	}

	_, ok, retryErr := state.next(NewEvaluationContext(), 0)
	if ok || !errors.Is(retryErr, ErrEvaluationRowLimit) || !errors.Is(retryErr, closeErr) {
		t.Fatalf("cleanup retry=(ok=%t, err=%v), want original read and cleanup causes", ok, retryErr)
	}
	if state.iterator != nil || iterator.pending || iterator.nextCalls != 1 || iterator.closeCalls != 2 {
		t.Fatalf("after cleanup retry: child-retained=%t pending=%t next=%d close=%d",
			state.iterator == iterator, iterator.pending, iterator.nextCalls, iterator.closeCalls)
	}
}


type ownedColumnListSourceIterator struct {
	rows []Value
	index int
	ownedNextCalls int
	releaseCalls int
	closeCalls int
}

func (it *ownedColumnListSourceIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	return it.nextOwned(ctx)
}

func (it *ownedColumnListSourceIterator) nextOwned(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	it.ownedNextCalls++
	return row, true, nil
}

func (it *ownedColumnListSourceIterator) releasePublishedRowReservation() error {
	it.releaseCalls++
	return nil
}

func (it *ownedColumnListSourceIterator) Close() error {
	it.closeCalls++
	return nil
}

func TestTableColumnListReleasesOwnedRowsAfterColumnRead(t *testing.T) {
	source := &ownedColumnListSourceIterator{rows: []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(31)}),
	}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	state := &tableColumnListState{table: table, column: "id"}

	value, ok, err := state.next(NewEvaluationContext(), 0)
	if err != nil || !ok || value.String() != "31" {
		t.Fatalf("column read=(%v,%t,%v), want 31", value, ok, err)
	}
	if source.ownedNextCalls != 1 || source.releaseCalls != 1 {
		t.Fatalf("source owned Next/release calls=%d/%d, want 1/1",
			source.ownedNextCalls, source.releaseCalls)
	}
}

func TestTableColumnListReleasesOwnedRowsWhileReplayingCachedPrefix(t *testing.T) {
	source := &ownedColumnListSourceIterator{rows: []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(41)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(42)}),
	}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	state := &tableColumnListState{table: table, column: "id", index: 1}

	value, ok, err := state.next(NewEvaluationContext(), 1)
	if err != nil || !ok || value.String() != "42" {
		t.Fatalf("replayed column read=(%v,%t,%v), want 42", value, ok, err)
	}
	if source.ownedNextCalls != 2 || source.releaseCalls != 2 {
		t.Fatalf("source owned Next/release calls=%d/%d, want 2/2 including cached-prefix replay",
			source.ownedNextCalls, source.releaseCalls)
	}
}
