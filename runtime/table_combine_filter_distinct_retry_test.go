package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-46: retry crosses the Combine -> Filter -> Distinct iterator chain.
// A transient predicate failure must not advance the upstream Combine row or
// replay already committed work in another operator layer.
func TestCombineFilterDistinctPipelineResumesAcrossEvaluationContexts(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		retryTestRow(1), retryTestRow(2),
	})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		retryTestRow(2), retryTestRow(3),
	})
	if err != nil { t.Fatal(err) }

	combinedValue, err := tableCombine([]Value{ListValue(TableValue(left), TableValue(right))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	combined, ok := combinedValue.Table()
	if !ok { t.Fatal("Table.Combine did not return a table") }

	predicateCalls := 0
	predicate := retryTestFunction("retry-once", func(args []Value) (Value, error) {
		predicateCalls++
		if predicateCalls == 1 { return Value{}, context.Canceled }
		return LogicalValue(true), nil
	})
	filtered, err := combined.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	distinct, err := filtered.DistinctLazy()
	if err != nil { t.Fatal(err) }

	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	firstContext := NewEvaluationContext()
	if _, hasRow, err := iterator.Next(firstContext); hasRow || !errors.Is(err, context.Canceled) {
		t.Fatalf("first pipeline Next=(hasRow=%v, err=%v), want transient cancellation", hasRow, err)
	}

	for i, want := range []string{"1", "2", "3"} {
		row, hasRow, err := iterator.Next(NewEvaluationContext())
		if err != nil || !hasRow {
			t.Fatalf("pipeline row %d=(hasRow=%v, err=%v), want a row", i, hasRow, err)
		}
		id, found, err := row.FieldWithContext("id", NewEvaluationContext())
		if err != nil || !found || id.String() != want {
			t.Fatalf("pipeline row %d id=(%v, found=%v, err=%v), want %s", i, id, found, err, want)
		}
	}
	if _, hasRow, err := iterator.Next(NewEvaluationContext()); err != nil || hasRow {
		t.Fatalf("pipeline EOF=(hasRow=%v, err=%v), want clean EOF", hasRow, err)
	}
	if predicateCalls != 5 {
		t.Fatalf("predicate calls=%d, want 5 (first row retried once, then four combined inputs)", predicateCalls)
	}
}
