package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-624 composes the buffering FillUp operator with Join and a resumable
// downstream predicate. A canceled predicate must not rebuild or skip a
// joined row when the consumer retries with a fresh evaluation context.
func TestFillUpJoinFilterPipelineResumesAfterPredicateCancellation(t *testing.T) {
	sourceRows := make([]Value, 0, 4)
	for _, id := range []Value{NullValue(), NumberFromInt64(2), NullValue(), NumberFromInt64(3)} {
		row, err := RecordValue(RecordField{Name: "id", Value: id})
		if err != nil {
			t.Fatal(err)
		}
		sourceRows = append(sourceRows, row)
	}
	sourceReads := 0
	leftSource, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number", Optional: true}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: sourceRows, consumed: &sourceReads}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	filledValue, err := tableFillUp([]Value{TableValue(leftSource), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	filled, ok := filledValue.Table()
	if !ok {
		t.Fatal("FillUp result is not a table")
	}

	rightRows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("two")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("three")}),
	}
	right, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}, {Name: "label", TypeName: "text"}}, rightRows)
	if err != nil {
		t.Fatal(err)
	}
	joined, err := filled.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}

	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "CancelFirstJoinedRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 {
				return Value{}, context.Canceled
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	plan := filtered.Plan()
	if plan.Operation != "Filter" || len(plan.Children) != 1 || plan.Children[0].Operation != "Join" {
		t.Fatalf("unexpected Filter -> Join plan: %#v", plan)
	}
	if len(plan.Children[0].Children) != 2 || plan.Children[0].Children[0].Operation != "FillUp" {
		t.Fatalf("expected Join left input to be FillUp: %#v", plan.Children[0])
	}

	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, hasRow, err := iterator.Next(NewEvaluationContext()); hasRow || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (hasRow=%v, err=%v), want transient cancellation", hasRow, err)
	}
	wantLabels := []string{"two", "two", "three", "three"}
	for i, want := range wantLabels {
		row, hasRow, err := iterator.Next(NewEvaluationContext())
		if err != nil || !hasRow {
			t.Fatalf("row %d = (hasRow=%v, err=%v), want joined row", i, hasRow, err)
		}
		label, found := row.Field("label")
		if !found {
			t.Fatalf("row %d is missing label", i)
		}
		if got, _ := label.Text(); got != want {
			t.Fatalf("row %d label=%q, want %q", i, got, want)
		}
	}
	if _, hasRow, err := iterator.Next(NewEvaluationContext()); err != nil || hasRow {
		t.Fatalf("EOF = (hasRow=%v, err=%v), want clean EOF", hasRow, err)
	}
	if sourceReads != 4 {
		t.Fatalf("FillUp source rows consumed=%d, want 4", sourceReads)
	}
	if predicateCalls != 5 {
		t.Fatalf("predicate calls=%d, want 5 (first joined row retried once)", predicateCalls)
	}
}
