package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"unsafe"
)

// Keep generated-list/table-chain equality lifecycle and retry regressions together in this module test file.
// P10-2055: a generated outer List yields a generated inner List, which in
// turn yields a lazy Table. Cancellation between the two table cursor reads
// must preserve every already-published generator value and the buffered row.
type equalityChainCancelIterator struct {
	row        Value
	cancel     context.CancelFunc
	delivered  bool
	nextCalls  int
	closeCalls int
}

func (it *equalityChainCancelIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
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

func (it *equalityChainCancelIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *equalityChainCancelIterator) tableIteratorCleanupPending() bool { return false }

func generatedEqualityList(next func(*EvaluationContext, int64) (Value, bool, error)) Value {
	generator := &listGeneratorData{next: next}
	return Value{kind: KindList, listGenerator: generator}
}

// equalityGeneratorCacheSlotBytes is the charge growBudgetedValueSlice adds to
// the consumer context for one cached List generator item.
const equalityGeneratorCacheSlotBytes = int64(unsafe.Sizeof(Value{}))

func TestValueEqualityResumesAcrossGeneratedListAndLazyTableChain(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(2055)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftTableIterator := &equalityChainCancelIterator{row: row, cancel: cancel}
	rightTableIterator := &equalityChainCancelIterator{row: row}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftTableIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightTableIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var leftInnerCalls, rightInnerCalls int
	leftInner := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftInnerCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return TableValue(leftTable), true, nil
	})
	rightInner := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		rightInnerCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return TableValue(rightTable), true, nil
	})

	var leftOuterCalls, rightOuterCalls int
	leftOuter := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftOuterCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return leftInner, true, nil
	})
	rightOuter := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		rightOuterCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return rightInner, true, nil
	})

	state := newValueEqualityState(leftOuter, rightOuter)
	if equal, err := state.Next(NewEvaluationContextWithContext(host)); equal || !errors.Is(err, context.Canceled) {
		t.Fatalf("first equality attempt = (%t, %v), want cancellation", equal, err)
	}
	if leftOuterCalls != 1 || rightOuterCalls != 1 || leftInnerCalls != 1 || rightInnerCalls != 1 {
		t.Fatalf("generator callbacks after cancellation: outer=(%d,%d) inner=(%d,%d), want only the produced index before cancellation",
			leftOuterCalls, rightOuterCalls, leftInnerCalls, rightInnerCalls)
	}
	if leftTableIterator.closeCalls != 0 || rightTableIterator.closeCalls != 0 {
		t.Fatalf("transient cancellation closed cursors early: left=%d right=%d",
			leftTableIterator.closeCalls, rightTableIterator.closeCalls)
	}

	// A too-small destination must not steal the retained stack reservation
	// or disturb the live Table cursors and the left row buffered before
	// cancellation. A later healthy context must resume from that checkpoint.
	reservation := state.pendingReservation
	if reservation == nil || reservation.Bytes() == 0 {
		t.Fatal("canceled nested comparison did not retain its child-frame reservation")
	}
	retainedBytes := reservation.Bytes()
	origin := reservation.Context()
	tooSmall := NewEvaluationContextWithLimits(nil, 100, retainedBytes-1)
	if equal, transferErr := state.Next(tooSmall); equal || !errors.Is(transferErr, ErrEvaluationByteLimit) {
		t.Fatalf("undersized nested transfer = (%t, %v), want byte-budget error", equal, transferErr)
	}
	if state.pendingReservation != reservation || reservation.Context() != origin || reservation.Bytes() != retainedBytes {
		t.Fatal("failed nested transfer changed retained reservation ownership")
	}
	if leftTableIterator.nextCalls != 1 || rightTableIterator.nextCalls != 0 ||
		leftTableIterator.closeCalls != 0 || rightTableIterator.closeCalls != 0 {
		t.Fatalf("failed transfer disturbed cursors: next=(%d,%d) close=(%d,%d), want 1/0 and 0/0",
			leftTableIterator.nextCalls, rightTableIterator.nextCalls,
			leftTableIterator.closeCalls, rightTableIterator.closeCalls)
	}
	if tooSmall.BytesConsumed() != 0 {
		t.Fatalf("undersized destination consumed %d bytes, want zero", tooSmall.BytesConsumed())
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("resumed nested equality = (%t, %v), want (true, nil)", equal, err)
	}
	if leftOuterCalls != 2 || rightOuterCalls != 2 || leftInnerCalls != 2 || rightInnerCalls != 2 {
		t.Fatalf("resume replayed generator callbacks: outer=(%d,%d) inner=(%d,%d), want value plus EOF probe after resume",
			leftOuterCalls, rightOuterCalls, leftInnerCalls, rightInnerCalls)
	}
	// Each cursor is read once to learn its first row. The canceled attempt
	// retains both buffered rows, so the resumed attempt compares them without
	// rereading either cursor and then probes both for EOF exactly once.
	if leftTableIterator.nextCalls != 2 || rightTableIterator.nextCalls != 2 {
		t.Fatalf("table Next calls: left=%d right=%d, want 2 each (buffered rows are not reread)",
			leftTableIterator.nextCalls, rightTableIterator.nextCalls)
	}
	if leftTableIterator.closeCalls != 1 || rightTableIterator.closeCalls != 1 {
		t.Fatalf("table Close calls: left=%d right=%d, want exactly one each",
			leftTableIterator.closeCalls, rightTableIterator.closeCalls)
	}
	if got := state.pendingReservation; got != nil {
		t.Fatalf("equality retained frame reservation after completion: %p", got)
	}
}


// equalityMismatchIterator exposes a finite sequence and records whether
// structural equality stops reading once a row proves the tables unequal.
type equalityMismatchIterator struct {
	rows       []Value
	nextCalls  int
	closeCalls int
}

func (it *equalityMismatchIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls > len(it.rows) {
		return Value{}, false, nil
	}
	return it.rows[it.nextCalls-1], true, nil
}

func (it *equalityMismatchIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *equalityMismatchIterator) tableIteratorCleanupPending() bool { return false }

// P10-2057: an early table-row mismatch inside two generated List frames must
// close both nested cursors, release the equality reservation, and avoid
// consuming rows that cannot affect the result.
func TestValueEqualityClosesNestedGeneratedTableCursorsAfterMismatch(t *testing.T) {
	leftFirst := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})
	rightFirst := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(2)})
	leftSecond := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(3)})
	rightSecond := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(3)})

	leftIterator := &equalityMismatchIterator{rows: []Value{leftFirst, leftSecond}}
	rightIterator := &equalityMismatchIterator{rows: []Value{rightFirst, rightSecond}}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var leftInnerCalls, rightInnerCalls, leftOuterCalls, rightOuterCalls int
	leftInner := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftInnerCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return TableValue(leftTable), true, nil
	})
	rightInner := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		rightInnerCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return TableValue(rightTable), true, nil
	})
	leftOuter := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftOuterCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return leftInner, true, nil
	})
	rightOuter := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		rightOuterCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return rightInner, true, nil
	})

	state := newValueEqualityState(leftOuter, rightOuter)
	equal, err := state.Next(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("tables with different first rows compared equal")
	}
	if leftIterator.nextCalls != 1 || rightIterator.nextCalls != 1 {
		t.Fatalf("table rows consumed after decisive mismatch: left=%d right=%d, want 1 each",
			leftIterator.nextCalls, rightIterator.nextCalls)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested table Close calls: left=%d right=%d, want exactly one each",
			leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if leftOuterCalls != 1 || rightOuterCalls != 1 || leftInnerCalls != 1 || rightInnerCalls != 1 {
		t.Fatalf("generated callbacks: outer=(%d,%d) inner=(%d,%d), want one each",
			leftOuterCalls, rightOuterCalls, leftInnerCalls, rightInnerCalls)
	}
	if state.pendingReservation != nil {
		t.Fatal("equality retained frame reservation after decisive mismatch")
	}
}


// retryOnceEqualityIterator injects a single transient producer error before
// publishing its row. It lets the equality test verify that the opposite
// cursor's already-buffered row survives the failed attempt.
type retryOnceEqualityIterator struct {
	row        Value
	firstErr   error
	delivered  bool
	nextCalls  int
	closeCalls int
}

func (it *retryOnceEqualityIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.firstErr != nil {
		err := it.firstErr
		it.firstErr = nil
		return Value{}, false, err
	}
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	return it.row, true, nil
}

func (it *retryOnceEqualityIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *retryOnceEqualityIterator) tableIteratorCleanupPending() bool { return false }

// P10-2058: a transient right-side iterator failure must not discard or
// re-consume the row already buffered from the left-side iterator.
func TestValueEqualityResumesBufferedTableRowAfterPeerIteratorError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(2058)})
	// The injected failure must be recognizably transient, otherwise the
	// validating cursor wrapper treats it as terminal and finalizes itself.
	transientErr := fmt.Errorf("transient right table read failure: %w", ErrEvaluationWorkLimit)
	leftIterator := &retryOnceEqualityIterator{row: row}
	rightIterator := &retryOnceEqualityIterator{row: row, firstErr: transientErr}

	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(leftTable), TableValue(rightTable))
	if equal, err := state.Next(NewEvaluationContext()); equal || !errors.Is(err, transientErr) {
		t.Fatalf("first equality attempt = (%t, %v), want transient right iterator error", equal, err)
	}
	if leftIterator.nextCalls != 1 || rightIterator.nextCalls != 1 {
		t.Fatalf("calls after transient failure: left=%d right=%d, want 1 each",
			leftIterator.nextCalls, rightIterator.nextCalls)
	}
	if leftIterator.closeCalls != 0 || rightIterator.closeCalls != 0 {
		t.Fatalf("transient error closed live cursors: left=%d right=%d, want 0 each",
			leftIterator.closeCalls, rightIterator.closeCalls)
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("resumed equality = (%t, %v), want (true, nil)", equal, err)
	}
	if leftIterator.nextCalls != 2 {
		t.Fatalf("left iterator calls = %d, want 2 (one row plus EOF; buffered row must not be reread)", leftIterator.nextCalls)
	}
	if rightIterator.nextCalls != 3 {
		t.Fatalf("right iterator calls = %d, want 3 (transient error, row, EOF)", rightIterator.nextCalls)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("final Close calls: left=%d right=%d, want exactly one each",
			leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if state.pendingReservation != nil {
		t.Fatal("equality retained frame reservation after successful resume")
	}
}


type factoryRetryEqualityIterator struct {
	row        Value
	delivered  bool
	nextCalls  int
	closeCalls int
}

func (it *factoryRetryEqualityIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	return it.row, true, nil
}

func (it *factoryRetryEqualityIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *factoryRetryEqualityIterator) tableIteratorCleanupPending() bool { return false }

// P10-2059: if the right Table iterator factory fails after the left cursor
// opens, the left cursor must be closed before the equality state retries.
func TestValueEqualityRetriesAfterRightTableIteratorFactoryFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(2059)})
	leftIterators := []*factoryRetryEqualityIterator{}
	rightIterator := &factoryRetryEqualityIterator{row: row}
	transientErr := errors.New("right table iterator factory unavailable")
	rightFactoryCalls := 0

	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		iterator := &factoryRetryEqualityIterator{row: row}
		leftIterators = append(leftIterators, iterator)
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		if rightFactoryCalls == 1 {
			return nil, transientErr
		}
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(leftTable), TableValue(rightTable))
	if equal, err := state.Next(NewEvaluationContext()); equal || !errors.Is(err, transientErr) {
		t.Fatalf("first equality attempt = (%t, %v), want right factory error", equal, err)
	}
	if len(leftIterators) != 1 || leftIterators[0].closeCalls != 1 {
		t.Fatalf("left cursor after right factory failure: created=%d closeCalls=%v, want one cursor closed once",
			len(leftIterators), func() int {
				if len(leftIterators) == 0 {
					return 0
				}
				return leftIterators[0].closeCalls
			}())
	}
	if rightFactoryCalls != 1 {
		t.Fatalf("right factory calls after first attempt = %d, want 1", rightFactoryCalls)
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("resumed equality = (%t, %v), want (true, nil)", equal, err)
	}
	if len(leftIterators) != 2 {
		t.Fatalf("left cursor creations = %d, want 2 (failed attempt plus retry)", len(leftIterators))
	}
	if leftIterators[0].closeCalls != 1 || leftIterators[1].closeCalls != 1 {
		t.Fatalf("left cursor close counts = (%d,%d), want exactly one each",
			leftIterators[0].closeCalls, leftIterators[1].closeCalls)
	}
	if rightFactoryCalls != 2 {
		t.Fatalf("right factory calls = %d, want 2", rightFactoryCalls)
	}
	if rightIterator.closeCalls != 1 {
		t.Fatalf("right cursor close calls = %d, want 1", rightIterator.closeCalls)
	}
	if state.pendingReservation != nil {
		t.Fatal("equality retained frame reservation after successful retry")
	}
}


// P10-2060: a failed retained-byte transfer must preserve the old owner and
// leave the equality cursors buffered for a later context with sufficient budget.
func TestValueEqualityReservationTransferFailurePreservesBufferedGeneratedRows(t *testing.T) {
	var leftOuterCalls, rightOuterCalls int
	leftInner := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(2060), true, nil
	})
	rightInner := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(2060), true, nil
	})
	leftOuter := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftOuterCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return leftInner, true, nil
	})
	rightOuter := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		rightOuterCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return rightInner, true, nil
	})

	state := newValueEqualityState(leftOuter, rightOuter)
	origin := NewEvaluationContextWithLimits(nil, 3, 4096)
	if equal, err := state.Next(origin); equal || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("initial equality = (%t, %v), want row-budget exhaustion after parent buffering", equal, err)
	}
	if state.pendingReservation == nil || state.pendingReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("retained reservation = %#v, want one child-frame reservation (%d bytes)",
			state.pendingReservation, valueEqualityPairRetainedBytes)
	}
	if leftOuterCalls != 1 || rightOuterCalls != 1 {
		t.Fatalf("outer generator callbacks = (%d,%d), want one each before pause", leftOuterCalls, rightOuterCalls)
	}
	// The origin also owns the one-slot item cache each outer generator grew
	// while producing its first value; those caches belong to the input Values.
	outerCacheBytes := 2 * equalityGeneratorCacheSlotBytes
	if got := origin.BytesConsumed(); got != valueEqualityPairRetainedBytes+outerCacheBytes {
		t.Fatalf("origin byte charge = %d, want retained frame %d plus outer generator caches %d",
			got, valueEqualityPairRetainedBytes, outerCacheBytes)
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, valueEqualityPairRetainedBytes-1)
	if equal, err := state.Next(tooSmall); equal || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized transfer = (%t, %v), want byte-budget error", equal, err)
	}
	if state.pendingReservation.Context() != origin || state.pendingReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatal("failed transfer changed retained reservation owner or balance")
	}
	if origin.BytesConsumed() != valueEqualityPairRetainedBytes+outerCacheBytes || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("charges after failed transfer: origin=%d destination=%d, want %d/0",
			origin.BytesConsumed(), tooSmall.BytesConsumed(), valueEqualityPairRetainedBytes+outerCacheBytes)
	}
	if leftOuterCalls != 1 || rightOuterCalls != 1 {
		t.Fatalf("failed transfer replayed parent generators: (%d,%d), want one each", leftOuterCalls, rightOuterCalls)
	}

	retry := NewEvaluationContext()
	equal, err := state.Next(retry)
	if err != nil || !equal {
		t.Fatalf("healthy transfer retry = (%t, %v), want (true, nil)", equal, err)
	}
	if leftOuterCalls != 2 || rightOuterCalls != 2 {
		t.Fatalf("outer callbacks after successful resume = (%d,%d), want one value and one EOF probe each",
			leftOuterCalls, rightOuterCalls)
	}
	if state.pendingReservation != nil {
		t.Fatal("retained reservation remained after equality completed")
	}
	if origin.BytesConsumed() != outerCacheBytes || tooSmall.BytesConsumed() != 0 || retry.BytesConsumed() != outerCacheBytes {
		t.Fatalf("byte charges after completion origin/undersized/retry=%d/%d/%d, want generator caches only (%d/0/%d)",
			origin.BytesConsumed(), tooSmall.BytesConsumed(), retry.BytesConsumed(), outerCacheBytes, outerCacheBytes)
	}
}


// P10-2061: a reservation may transfer successfully to a context that is
// already canceled. Cancellation must pause the state without losing ownership,
// buffered values, or the ability to transfer again to a healthy context.
func TestValueEqualityCanceledContextBeforeReservationTransferCanResume(t *testing.T) {
	var leftCalls, rightCalls int
	leftChild := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(2061), true, nil
	})
	rightChild := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(2061), true, nil
	})
	left := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return leftChild, true, nil
	})
	right := generatedEqualityList(func(_ *EvaluationContext, index int64) (Value, bool, error) {
		rightCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		return rightChild, true, nil
	})

	state := newValueEqualityState(left, right)
	origin := NewEvaluationContextWithLimits(nil, 3, 4096)
	if equal, err := state.Next(origin); equal || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("initial equality = (%t, %v), want row-budget pause", equal, err)
	}
	reservation := state.pendingReservation
	if reservation == nil || reservation.Context() != origin || reservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatal("initial retained frame reservation was not established on origin context")
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := NewEvaluationContextWithLimits(host, 100, valueEqualityPairRetainedBytes)
	if equal, err := state.Next(canceled); equal || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled destination = (%t, %v), want context cancellation", equal, err)
	}
	if state.pendingReservation != reservation || reservation.Context() != origin || reservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatal("canceled destination changed retained reservation ownership")
	}
	// Cancellation is checked before ownership transfer. The retained frame
	// therefore stays charged to the origin until a healthy retry can accept it.
	// The one-slot caches grown by the outer generators also remain on origin.
	outerCacheBytes := 2 * equalityGeneratorCacheSlotBytes
	if origin.BytesConsumed() != outerCacheBytes+valueEqualityPairRetainedBytes || canceled.BytesConsumed() != 0 {
		t.Fatalf("charges after canceled attempt: origin=%d canceled=%d, want %d/0",
			origin.BytesConsumed(), canceled.BytesConsumed(), outerCacheBytes+valueEqualityPairRetainedBytes)
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("canceled attempt replayed outer generators: (%d,%d), want one each", leftCalls, rightCalls)
	}

	retry := NewEvaluationContext()
	equal, err := state.Next(retry)
	if err != nil || !equal {
		t.Fatalf("healthy retry = (%t, %v), want (true, nil)", equal, err)
	}
	if leftCalls != 2 || rightCalls != 2 {
		t.Fatalf("outer generator callbacks after completion = (%d,%d), want one value plus EOF probe", leftCalls, rightCalls)
	}
	if state.pendingReservation != nil {
		t.Fatal("retained reservation remained after successful comparison")
	}
	if origin.BytesConsumed() != outerCacheBytes || canceled.BytesConsumed() != 0 || retry.BytesConsumed() != outerCacheBytes {
		t.Fatalf("charges after completion origin/canceled/retry=%d/%d/%d, want generator caches only (%d/0/%d)",
			origin.BytesConsumed(), canceled.BytesConsumed(), retry.BytesConsumed(), outerCacheBytes, outerCacheBytes)
	}
}


type equalityStaggeredCloseIterator struct {
	pendingOnError bool
	pending        bool
	closeCalls     int
	firstErr       error
}

func (it *equalityStaggeredCloseIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *equalityStaggeredCloseIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		it.pending = it.pendingOnError
		return it.firstErr
	}
	it.pending = false
	return nil
}

func (it *equalityStaggeredCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2062: one cursor can retain cleanup while its peer reports a completed
// cleanup diagnostic. The completed peer must be detached, while the shared
// frame reservation stays owned until the remaining cursor is closed.
func TestValueEqualityCloseDetachesCompletedPeerBeforeRetryingPendingCursor(t *testing.T) {
	origin := NewEvaluationContext()
	state := &valueEqualityState{pending: []valueEqualityPair{{}}}
	if err := state.reservePendingFrame(origin); err != nil {
		t.Fatalf("reserve frame: %v", err)
	}
	leftErr := errors.New("left cursor cleanup still pending")
	rightErr := errors.New("right cursor cleanup completed with diagnostic")
	left := &equalityStaggeredCloseIterator{firstErr: leftErr, pendingOnError: true}
	right := &equalityStaggeredCloseIterator{firstErr: rightErr, pendingOnError: false}
	state.pending[0].leftTableIterator = left
	state.pending[0].rightTableIterator = right

	if err := state.Close(); !errors.Is(err, leftErr) || !errors.Is(err, rightErr) {
		t.Fatalf("first Close error = %v, want both independent cleanup diagnostics", err)
	}
	if state.pending[0].leftTableIterator != left || state.pending[0].rightTableIterator != nil {
		t.Fatal("first Close did not retain only the cursor with pending cleanup")
	}
	if left.closeCalls != 1 || right.closeCalls != 1 {
		t.Fatalf("first close calls left/right=%d/%d, want 1/1", left.closeCalls, right.closeCalls)
	}
	if state.pendingReservation == nil || state.pendingReservation.Context() != origin || origin.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatal("shared frame reservation was released while a cursor still owned pending cleanup")
	}

	if err := state.Close(); err != nil {
		t.Fatalf("second Close after pending cursor recovery: %v", err)
	}
	if len(state.pending) != 0 {
		t.Fatalf("pending frames after completed cleanup = %d, want 0", len(state.pending))
	}
	if left.closeCalls != 2 || right.closeCalls != 1 {
		t.Fatalf("close calls after retry left/right=%d/%d, want 2/1", left.closeCalls, right.closeCalls)
	}
	if state.pendingReservation != nil || origin.BytesConsumed() != 0 {
		t.Fatalf("reservation after cleanup retry = %#v, bytes=%d, want nil/0", state.pendingReservation, origin.BytesConsumed())
	}
}

type equalityPersistentCleanupFailureIterator struct {
	closeCalls int
	cause      error
	diagnostic error
}

func (it *equalityPersistentCleanupFailureIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *equalityPersistentCleanupFailureIterator) Close() error {
	it.closeCalls++
	return errors.Join(it.cause, it.diagnostic)
}

func (it *equalityPersistentCleanupFailureIterator) tableIteratorCleanupPending() bool {
	return true
}

func countEqualityErrorCause(err, target error) int {
	if err == nil {
		return 0
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		count := 0
		for _, child := range many.Unwrap() {
			count += countEqualityErrorCause(child, target)
		}
		return count
	}
	if one, ok := err.(interface{ Unwrap() error }); ok {
		if err == target {
			return 1
		}
		return countEqualityErrorCause(one.Unwrap(), target)
	}
	if err == target {
		return 1
	}
	return 0
}

// P10-2063: terminal cleanup retries must not grow the error tree by joining
// the same underlying failure on every Next call.
func TestValueEqualityTerminalCleanupRetryDeduplicatesErrorCauses(t *testing.T) {
	cause := errors.New("persistent cursor cleanup failure")
	diagnostic := errors.New("retry cleanup diagnostic")
	iterator := &equalityPersistentCleanupFailureIterator{cause: cause, diagnostic: diagnostic}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: iterator}},
		terminalErr: cause,
		done: true,
	}
	ctx := NewEvaluationContext()

	for attempt := 1; attempt <= 5; attempt++ {
		_, err := state.Next(ctx)
		if !errors.Is(err, cause) {
			t.Fatalf("Next attempt %d error = %v, want cause %v", attempt, err, cause)
		}
		if got := countEqualityErrorCause(state.terminalErr, cause); got != 1 {
			t.Fatalf("terminal error contains cause %d times after attempt %d, want exactly once: %v", got, attempt, state.terminalErr)
		}
		if got := countEqualityErrorCause(state.terminalErr, diagnostic); got != 1 {
			t.Fatalf("terminal error contains diagnostic %d times after attempt %d, want exactly once: %v", got, attempt, state.terminalErr)
		}
	}
	if iterator.closeCalls != 5 {
		t.Fatalf("cleanup retry calls = %d, want 5", iterator.closeCalls)
	}
}

type equalityRecoveringCleanupIterator struct {
	closeCalls int
	failures   int
	cause      error
}

func (it *equalityRecoveringCleanupIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *equalityRecoveringCleanupIterator) Close() error {
	it.closeCalls++
	if it.closeCalls <= it.failures {
		return errors.Join(it.cause, errors.New("transient cleanup retry"))
	}
	return nil
}

func (it *equalityRecoveringCleanupIterator) tableIteratorCleanupPending() bool {
	return it.closeCalls <= it.failures
}

// P10-2064: successful cleanup after terminal retries releases ownership but
// must not erase the diagnostic that made the comparison terminal.
func TestValueEqualityTerminalCleanupRecoveryPreservesHistoricalError(t *testing.T) {
	cause := errors.New("terminal equality cleanup failure")
	iterator := &equalityRecoveringCleanupIterator{failures: 2, cause: cause}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: iterator}},
		terminalErr: cause,
		done: true,
	}
	ctx := NewEvaluationContext()

	for attempt := 1; attempt <= 3; attempt++ {
		_, err := state.Next(ctx)
		if !errors.Is(err, cause) {
			t.Fatalf("Next attempt %d error = %v, want historical cause %v", attempt, err, cause)
		}
		if got := countEqualityErrorCause(state.terminalErr, cause); got != 1 {
			t.Fatalf("historical cause count after attempt %d = %d, want 1: %v", attempt, got, state.terminalErr)
		}
	}
	if iterator.closeCalls != 3 {
		t.Fatalf("Close calls = %d, want 3", iterator.closeCalls)
	}
	if len(state.pending) != 0 {
		t.Fatalf("pending frames after successful cleanup = %d, want 0", len(state.pending))
	}
	if state.pendingReservation != nil {
		t.Fatal("pending reservation retained after all cleanup completed")
	}
	if _, err := state.Next(ctx); !errors.Is(err, cause) {
		t.Fatalf("terminal Next after cleanup = %v, want preserved historical cause", err)
	}
	if iterator.closeCalls != 3 {
		t.Fatalf("Close called again after ownership release: %d calls, want 3", iterator.closeCalls)
	}
}


// P10-2283: a Table parent advances exactly once when it publishes a row
// comparison frame, including when the child pauses on the row budget.
func TestValueEqualityTableParentIndexAdvancesOnceAcrossBudgetPause(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(2283)})
	leftIterator := &equalityMismatchIterator{rows: []Value{row}}
	rightIterator := &equalityMismatchIterator{rows: []Value{row}}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(leftTable), TableValue(rightTable))
	limited := NewEvaluationContextWithLimits(nil, 3, 4096)
	if equal, err := state.Next(limited); equal || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited equality = (%t, %v), want row-budget pause", equal, err)
	}
	if len(state.pending) != 2 {
		t.Fatalf("pending frames after pause = %d, want table parent and row child", len(state.pending))
	}
	if got := state.pending[0].index; got != 1 {
		t.Fatalf("table parent index after publishing one row = %d, want 1", got)
	}
	if state.pending[0].childFrameReserved {
		t.Fatal("table parent retained a child-frame reservation after publishing the child")
	}
	if state.pendingReservation == nil || state.pendingReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("retained reservation = %#v, want one row-child frame (%d bytes)",
			state.pendingReservation, valueEqualityPairRetainedBytes)
	}
	if leftIterator.nextCalls != 1 || rightIterator.nextCalls != 1 {
		t.Fatalf("table reads before pause = (%d,%d), want one row each", leftIterator.nextCalls, rightIterator.nextCalls)
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("resumed equality = (%t, %v), want (true, nil)", equal, err)
	}
	if leftIterator.nextCalls != 2 || rightIterator.nextCalls != 2 {
		t.Fatalf("table reads after resume = (%d,%d), want one row and one EOF probe each", leftIterator.nextCalls, rightIterator.nextCalls)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("table close calls = (%d,%d), want exactly one each", leftIterator.closeCalls, rightIterator.closeCalls)
	}
}


// P10-2283: if reserving the child frame fails after both Table rows have
// been read, keep both rows buffered and leave the parent index untouched.
func TestValueEqualityTableChildReservationFailurePreservesBufferedRows(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(22831)})
	leftIterator := &equalityMismatchIterator{rows: []Value{row}}
	rightIterator := &equalityMismatchIterator{rows: []Value{row}}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(leftTable), TableValue(rightTable))
	limited := NewEvaluationContextWithLimits(nil, 100, valueEqualityPairRetainedBytes-1)
	if equal, err := state.Next(limited); equal || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited equality = (%t, %v), want child-frame reservation failure", equal, err)
	}
	if len(state.pending) != 1 {
		t.Fatalf("pending frames after reservation failure = %d, want only Table parent", len(state.pending))
	}
	parent := &state.pending[0]
	if parent.index != 0 || parent.leftTableReady != true || parent.rightTableReady != true {
		t.Fatalf("Table parent after reservation failure: index=%d ready=%t/%t, want 0/true/true",
			parent.index, parent.leftTableReady, parent.rightTableReady)
	}
	if parent.childFrameReserved {
		t.Fatal("Table parent marked child frame reserved after failed reservation")
	}
	if leftIterator.nextCalls != 1 || rightIterator.nextCalls != 1 {
		t.Fatalf("Table reads before retry = (%d,%d), want one buffered row each", leftIterator.nextCalls, rightIterator.nextCalls)
	}
	if state.pendingReservation == nil || state.pendingReservation.Bytes() != 0 {
		t.Fatalf("reservation after failed reserve = %#v, want zero-byte retryable reservation", state.pendingReservation)
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("resumed equality = (%t, %v), want (true, nil)", equal, err)
	}
	if leftIterator.nextCalls != 2 || rightIterator.nextCalls != 2 {
		t.Fatalf("Table reads after resume = (%d,%d), want buffered row reuse plus EOF probe", leftIterator.nextCalls, rightIterator.nextCalls)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("Table close calls = (%d,%d), want exactly one each", leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if state.pendingReservation != nil {
		t.Fatal("retained reservation remained after successful resume")
	}
}


// P10-2283: combine a transient peer-read failure with a subsequent child
// reservation failure; neither retry may discard or reread the buffered row.
func TestValueEqualityTableBufferedRowsSurviveReadAndReservationRetries(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(22832)})
	transientErr := fmt.Errorf("transient peer table read: %w", ErrEvaluationWorkLimit)
	leftIterator := &retryOnceEqualityIterator{row: row}
	rightIterator := &retryOnceEqualityIterator{row: row, firstErr: transientErr}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(leftTable), TableValue(rightTable))
	if equal, err := state.Next(NewEvaluationContext()); equal || !errors.Is(err, transientErr) {
		t.Fatalf("first equality attempt = (%t, %v), want transient peer-read error", equal, err)
	}
	if len(state.pending) != 1 {
		t.Fatalf("pending frames after peer-read error = %d, want 1", len(state.pending))
	}
	if !state.pending[0].leftTableReady || state.pending[0].rightTableReady {
		t.Fatalf("buffer state after peer-read error = ready:%t/%t, want true/false",
			state.pending[0].leftTableReady, state.pending[0].rightTableReady)
	}
	if leftIterator.nextCalls != 1 || rightIterator.nextCalls != 1 {
		t.Fatalf("iterator calls after peer-read error = (%d,%d), want 1/1",
			leftIterator.nextCalls, rightIterator.nextCalls)
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, valueEqualityPairRetainedBytes-1)
	if equal, err := state.Next(tooSmall); equal || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second equality attempt = (%t, %v), want child reservation byte-limit error", equal, err)
	}
	if len(state.pending) != 1 {
		t.Fatalf("pending frames after reservation error = %d, want 1", len(state.pending))
	}
	if !state.pending[0].leftTableReady || !state.pending[0].rightTableReady {
		t.Fatalf("buffer state after reservation error = ready:%t/%t, want true/true",
			state.pending[0].leftTableReady, state.pending[0].rightTableReady)
	}
	if state.pending[0].index != 0 {
		t.Fatalf("Table parent index after failed reservation = %d, want 0", state.pending[0].index)
	}
	if leftIterator.nextCalls != 1 || rightIterator.nextCalls != 2 {
		t.Fatalf("iterator calls after reservation error = (%d,%d), want 1/2",
			leftIterator.nextCalls, rightIterator.nextCalls)
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("healthy retry = (%t, %v), want (true, nil)", equal, err)
	}
	if leftIterator.nextCalls != 2 || rightIterator.nextCalls != 3 {
		t.Fatalf("iterator calls after healthy retry = (%d,%d), want 2/3",
			leftIterator.nextCalls, rightIterator.nextCalls)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("iterator Close calls = (%d,%d), want exactly one each",
			leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if state.pendingReservation != nil {
		t.Fatal("retained reservation remained after successful equality")
	}
}
