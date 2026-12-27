package runtime

import "testing"

func TestFilterProjectDistinctFusesAndUsesSourcePredicateShape(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "visible", Value: LogicalValue(true)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "visible", Value: LogicalValue(false)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "visible", Value: LogicalValue(true)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "visible", Value: LogicalValue(true)}),
	}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "visible"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &consumed}, nil
	})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepVisible", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			visible, found := args[0].Field("visible")
			if !found { return Value{}, ErrTypeMismatch }
			value, ok := visible.Logical()
			if !ok { return Value{}, ErrTypeMismatch }
			return LogicalValue(value), nil
		},
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }

	plan := distinct.Plan()
	if plan.Operation != "Distinct" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "SelectColumns" || len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Filter" {
		t.Fatalf("unexpected plan: %#v", plan)
	}
	iterator, stats, err := distinct.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next: ok=%v err=%v", ok, err) }
	id, _ := first.Field("id")
	if id.String() != "1" { t.Fatalf("first id=%s, want 1", id) }
	if consumed != 1 { t.Fatalf("consumed before first output=%d, want 1", consumed) }

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second Next: ok=%v err=%v", ok, err) }
	id, _ = second.Field("id")
	if id.String() != "2" { t.Fatalf("second id=%s, want 2", id) }
	if consumed != 3 { t.Fatalf("consumed before second output=%d, want 3", consumed) }

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%v err=%v", ok, err)
	}
	got := stats.Snapshot().Operators
	if v := got["Filter"]; v.RowsIn != 4 || v.RowsOut != 3 || v.RowsRejected != 1 || v.PredicateEvaluations != 4 {
		t.Fatalf("filter stats=%#v", v)
	}
	if v := got["Project"]; v.RowsIn != 3 || v.RowsOut != 3 {
		t.Fatalf("project stats=%#v", v)
	}
	if v := got["Distinct"]; v.RowsIn != 3 || v.RowsOut != 2 {
		t.Fatalf("distinct stats=%#v", v)
	}
}
