package runtime

import (
	"strings"
	"testing"
)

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
