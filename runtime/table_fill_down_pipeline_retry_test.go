package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-622: cancellation is retried through FillDown -> SelectRows -> Distinct.
// The predicate's first transient failure must not cause FillDown to lose its
// carry-forward state or cause the source row to be consumed twice.
func TestFillDownFilterDistinctPipelineResumesAfterPredicateCancellation(t *testing.T) {
	rows := make([]Value, 0, 3)
	for _, id := range []Value{NumberFromInt64(1), NullValue(), NumberFromInt64(2)} {
		row, err := RecordValue(RecordField{Name: "id", Value: id})
		if err != nil { t.Fatal(err) }
		rows = append(rows, row)
	}
	sourceReads := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number", Optional: true}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &sourceReads}, nil
	})
	if err != nil { t.Fatal(err) }
	filledValue, err := tableFillDown([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	filled, ok := filledValue.Table()
	if !ok { t.Fatal("FillDown result is not a table") }

	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "RetryOnce",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 { return Value{}, context.Canceled }
			return LogicalValue(true), nil
		},
	})
	filtered, err := filled.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	distinct, err := filtered.DistinctLazy()
	if err != nil { t.Fatal(err) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, hasRow, err := iterator.Next(NewEvaluationContext()); hasRow || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (hasRow=%v, err=%v), want transient cancellation", hasRow, err)
	}
	for i, want := range []string{"1", "2"} {
		row, hasRow, err := iterator.Next(NewEvaluationContext())
		if err != nil || !hasRow { t.Fatalf("row %d = (hasRow=%v, err=%v), want row", i, hasRow, err) }
		id, found := row.Field("id")
		if !found || id.String() != want { t.Fatalf("row %d id = %v found=%v, want %s", i, id, found, want) }
	}
	if _, hasRow, err := iterator.Next(NewEvaluationContext()); err != nil || hasRow {
		t.Fatalf("EOF = (hasRow=%v, err=%v), want clean EOF", hasRow, err)
	}
	if sourceReads != 3 { t.Fatalf("source rows consumed = %d, want 3", sourceReads) }
	if predicateCalls != 4 { t.Fatalf("predicate calls = %d, want 4 (first row retried once)", predicateCalls) }
}
