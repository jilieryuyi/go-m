package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-623 exercises retry after FillUp has buffered and reverse-filled its
// input, with lazy filtering and distinct elimination downstream.
func TestFillUpFilterDistinctPipelineResumesAfterPredicateCancellation(t *testing.T) {
	rows := make([]Value, 0, 5)
	for _, id := range []Value{NullValue(), NumberFromInt64(2), NullValue(), NumberFromInt64(3), NullValue()} {
		row, err := RecordValue(RecordField{Name: "id", Value: id})
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}

	sourceReads := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number", Optional: true}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &sourceReads}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	filledValue, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	filled, ok := filledValue.Table()
	if !ok {
		t.Fatal("FillUp result is not a table")
	}

	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "RetryFillUpOnce",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 {
				return Value{}, context.Canceled
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := filled.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := filtered.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, hasRow, err := iterator.Next(NewEvaluationContext()); hasRow || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (hasRow=%v, err=%v), want transient cancellation", hasRow, err)
	}
	for i, want := range []string{"2", "3", "null"} {
		row, hasRow, err := iterator.Next(NewEvaluationContext())
		if err != nil || !hasRow {
			t.Fatalf("row %d = (hasRow=%v, err=%v), want row", i, hasRow, err)
		}
		id, found := row.Field("id")
		if !found || id.String() != want {
			t.Fatalf("row %d id = %v found=%v, want %s", i, id, found, want)
		}
	}
	if _, hasRow, err := iterator.Next(NewEvaluationContext()); err != nil || hasRow {
		t.Fatalf("EOF = (hasRow=%v, err=%v), want clean EOF", hasRow, err)
	}
	if sourceReads != 5 {
		t.Fatalf("source rows consumed = %d, want 5", sourceReads)
	}
	if predicateCalls != 6 {
		t.Fatalf("predicate calls = %d, want 6 (first row retried once)", predicateCalls)
	}
}
