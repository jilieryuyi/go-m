package runtime

import (
	"errors"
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
	if err != nil { t.Fatalf("NewLazyTable: %v", err) }
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "BudgetedDistinctComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparerCalls++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK { return Value{}, errors.New("comparer row missing id") }
			return LogicalValue(left.String() == right.String()), nil
		},
	})
	distinct, err := table.DistinctLazyWithComparer(comparer)
	if err != nil { t.Fatalf("DistinctLazyWithComparer: %v", err) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }
	defer iterator.Close()

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok { t.Fatalf("first Next: ok=%t err=%v", ok, err) }
	if id, _ := first.Field("id"); id.String() != "1" { t.Fatalf("first id=%s, want 1", id) }
	retained := firstContext.BytesConsumed()
	if retained <= 0 { t.Fatal("Distinct retained index did not reserve bytes") }

	// This context can accept the retained Distinct index, but has no room
	// for the two temporary Value slots required by the comparer call.
	limited := NewEvaluationContextWithLimits(nil, 100, retained)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next: ok=%t err=%v, want callback argument budget failure", ok, err)
	}
	if comparerCalls != 0 { t.Fatalf("comparer calls after rejected argument admission=%d, want 0", comparerCalls) }
	if firstContext.BytesConsumed() != 0 { t.Fatalf("old context retained %d bytes after transfer, want 0", firstContext.BytesConsumed()) }
	if limited.BytesConsumed() != retained { t.Fatalf("limited context bytes=%d, want retained index balance %d", limited.BytesConsumed(), retained) }

	retryContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	last, ok, err := iterator.Next(retryContext)
	if err != nil || !ok { t.Fatalf("retry Next: ok=%t err=%v, want final unique row", ok, err) }
	if id, _ := last.Field("id"); id.String() != "2" { t.Fatalf("retry id=%s, want 2", id) }
	if comparerCalls != 2 { t.Fatalf("comparer calls=%d, want exactly 2 (duplicate and unique candidate)", comparerCalls) }
	if limited.BytesConsumed() != 0 { t.Fatalf("limited context retained %d bytes after successful transfer, want 0", limited.BytesConsumed()) }

	if _, ok, err := iterator.Next(retryContext); err != nil || ok { t.Fatalf("EOF Next: ok=%t err=%v, want clean EOF", ok, err) }
	if got := retryContext.BytesConsumed(); got != 0 { t.Fatalf("retry context retained %d bytes after EOF, want 0", got) }
}
