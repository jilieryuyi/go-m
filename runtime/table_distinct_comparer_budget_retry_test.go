package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// P10-1910 verifies that Distinct admits comparer argument storage before
// invoking user code, and that a failed callback-budget admission is retryable
// after the retained index is transferred to a larger evaluation context.
func TestDistinctComparerArgumentBudgetFailureDoesNotInvokeCallbackAndRetries(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: append([]Value(nil), rows...)}, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "BudgetedDistinctComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparerCalls++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK {
				return Value{}, errors.New("comparer row missing id")
			}
			return LogicalValue(left.String() == right.String()), nil
		},
	})
	distinct, err := table.DistinctLazyWithComparer(comparer)
	if err != nil {
		t.Fatalf("DistinctLazyWithComparer: %v", err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	if id, _ := first.Field("id"); id.String() != "1" {
		t.Fatalf("first id=%s, want 1", id)
	}
	retained := firstContext.BytesConsumed()
	if retained <= 0 {
		t.Fatal("Distinct retained index did not reserve bytes")
	}
	validationTotal := retained - (tableHashIndexBaseBytes + distinctFallbackEntryBytes)
	if validationTotal <= 0 {
		t.Fatalf("first context charge %d does not exceed the retained index reservation", retained)
	}

	// This context can accept the retained Distinct index, but has no room
	// for the two temporary Value slots required by the comparer call.
	limited := NewEvaluationContextWithLimits(nil, 100, retained)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next: ok=%t err=%v, want callback argument budget failure", ok, err)
	}
	if comparerCalls != 0 {
		t.Fatalf("comparer calls after rejected argument admission=%d, want 0", comparerCalls)
	}
	// The handoff moves only the detachable index reservation. The old context
	// keeps the row-normalization charges it accumulated, because those are
	// cumulative vetted work rather than a refundable retained allocation.
	if got := firstContext.BytesConsumed(); got != validationTotal {
		t.Fatalf("old context retained %d bytes after transfer, want its %d normalization bytes", got, validationTotal)
	}
	adopted := limited.BytesConsumed()
	// The limited context owns the transferred index reservation plus the
	// comparer-argument charge it admitted before rejecting the call.
	reservationMoved := tableHashIndexBaseBytes + distinctFallbackEntryBytes
	if adopted <= reservationMoved {
		t.Fatalf("limited context bytes=%d, want more than the transferred reservation %d", adopted, reservationMoved)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	last, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want final unique row", ok, err)
	}
	if id, _ := last.Field("id"); id.String() != "2" {
		t.Fatalf("retry id=%s, want 2", id)
	}
	if comparerCalls != 2 {
		t.Fatalf("comparer calls=%d, want exactly 2 (duplicate and unique candidate)", comparerCalls)
	}
	// The retry moves the reservation off the limited context again; only its
	// own row-normalization charge may remain.
	if got := limited.BytesConsumed(); got != adopted-reservationMoved {
		t.Fatalf("limited context retained %d bytes after successful transfer, want %d normalization bytes", got, adopted-reservationMoved)
	}

	beforeEOF := retryContext.BytesConsumed()
	if _, ok, err := iterator.Next(retryContext); err != nil || ok {
		t.Fatalf("EOF Next: ok=%t err=%v, want clean EOF", ok, err)
	}
	// EOF refunds the retained index reservation from its owning context while
	// leaving the accumulated row-normalization charges untouched.
	if got := retryContext.BytesConsumed(); got >= beforeEOF {
		t.Fatalf("retry context retained %d bytes after EOF, want less than its %d pre-EOF balance", got, beforeEOF)
	}
	if got := firstContext.BytesConsumed(); got != validationTotal {
		t.Fatalf("old context retained %d bytes after EOF, want %d normalization bytes", got, validationTotal)
	}
}

// P8-173: a comparer may successfully decide a duplicate and cancel the
// consumer before Distinct commits that decision. The next call must commit
// the cached decision without invoking user code again, then continue with
// the next source row.
func TestDistinctComparerDecisionSurvivesCancellationBeforeCommit(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "SameID",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparerCalls++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK {
				return Value{}, ErrTypeMismatch
			}
			equal := left.String() == right.String()
			if comparerCalls == 1 {
				cancel()
			}
			return LogicalValue(equal), nil
		},
	})
	distinct, err := source.DistinctLazyWithComparer(comparer)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	id, found := first.Field("id")
	if !found || id.String() != "1" {
		t.Fatalf("first row id=%v found=%t, want 1", id, found)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled comparer Next: ok=%t err=%v, want context.Canceled", ok, err)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls after cancellation=%d, want 1", comparerCalls)
	}

	last, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want next unique row", ok, err)
	}
	id, found = last.Field("id")
	if !found || id.String() != "2" {
		t.Fatalf("retry row id=%v found=%t, want 2", id, found)
	}
	if comparerCalls != 2 {
		t.Fatalf("comparer calls after retry=%d, want 2 (cached duplicate decision must not be replayed)", comparerCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
}

// P10-1904 ensures a user comparer panic is contained by the Distinct
// iterator boundary and follows the ordinary terminal cleanup path.
func TestDistinctComparerPanicBecomesTerminalIteratorError(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}),
		mustRecord(t, RecordField{Name: "id", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: append([]Value(nil), rows...)}, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}
	comparer := FunctionValue(&NativeFunction{
		Name: "P101904PanickingComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			panic("comparer callback failure")
		},
	})
	distinct, err := source.DistinctLazyWithComparer(comparer)
	if err != nil {
		t.Fatalf("DistinctLazyWithComparer: %v", err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next=(%t,%v), want first row", ok, err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || firstErr == nil || !strings.Contains(firstErr.Error(), "Table.Distinct comparer panicked") {
		t.Fatalf("panicking comparer Next=(%t,%v), want contained comparer panic error", ok, firstErr)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || retryErr == nil || retryErr.Error() != firstErr.Error() {
		t.Fatalf("terminal retry=(%t,%v), want cached terminal error %q", ok, retryErr, firstErr)
	}
	if closeErr := iterator.Close(); closeErr == nil || closeErr.Error() != firstErr.Error() {
		t.Fatalf("Close after comparer panic: %v, want cached terminal error %q", closeErr, firstErr)
	}
	if closeErr := iterator.Close(); closeErr == nil || closeErr.Error() != firstErr.Error() {
		t.Fatalf("repeated Close after comparer panic: %v, want cached terminal error %q", closeErr, firstErr)
	}
}
