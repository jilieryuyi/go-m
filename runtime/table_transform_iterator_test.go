package runtime

import (
	"errors"
	"testing"
)

func TestTransformTableIteratorRetriesPendingRowAfterCallbackError(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "value", Value: NumberFromInt64(7)})
	if err != nil {
		t.Fatal(err)
	}
	source := &sliceTableIterator{rows: []Value{row, mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(8)})}}
	transient := ErrEvaluationByteLimit
	calls := 0
	iterator := &transformTableIterator{
		inner: source,
		label: "test transform",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, transient
			}
			return value, nil
		},
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, transient) {
		t.Fatalf("first Next = (ok=%v, err=%v); want transient error", ok, err)
	}
	if source.index != 1 {
		t.Fatalf("source index after failed transform = %d; want 1", source.index)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v); want one row", ok, err)
	}
	value, found, err := got.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("retried row field: found=%v err=%v", found, err)
	}
	if number, valid := value.Number(); !valid || number.RatString() != "7" {
		t.Fatalf("retried row value = %v; want 7", value)
	}
	if calls != 2 {
		t.Fatalf("transform calls = %d; want 2", calls)
	}
	if source.index != 1 {
		t.Fatalf("source index after retry = %d; want 1 (no row loss or reread)", source.index)
	}
	if iterator.index != 1 {
		t.Fatalf("output index = %d; want 1", iterator.index)
	}
}

func TestTransformTableIteratorCloseReleasesPendingRow(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "value", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	source := &sliceTableIterator{rows: []Value{row}}
	iterator := &transformTableIterator{
		inner: source,
		label: "test transform",
		transform: func(Value, *EvaluationContext) (Value, error) {
			return Value{}, ErrEvaluationByteLimit
		},
	}
	if _, _, err := iterator.Next(NewEvaluationContext()); err == nil {
		t.Fatal("Next error = nil; want callback error")
	}
	if !iterator.hasPendingRow {
		t.Fatal("row was not retained after callback failure")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.hasPendingRow || iterator.pendingRow.IsValid() {
		t.Fatal("Close retained the pending row")
	}
}
