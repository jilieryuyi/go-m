package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestWindowFilterProjectDistinctCompositionPreservesOrderAndDemand(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "discard", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "keep", Value: LogicalValue(false)}, RecordField{Name: "discard", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "discard", Value: TextValue("c")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "discard", Value: TextValue("d")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "discard", Value: TextValue("e")}),
	}
	consumed, closed := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}, {Name: "discard"}}, func() (TableRowIterator, error) {
		return &pipelineCompositionIterator{rows: rows, consumed: &consumed, closes: &closed}, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.SliceRowsLazy(1, 4)
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepMarkedRows", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			value, found := args[0].Field("keep")
			if !found { return Value{}, ErrTypeMismatch }
			flag, ok := value.Logical()
			if !ok { return Value{}, ErrTypeMismatch }
			return LogicalValue(flag), nil
		},
	})
	filtered, err := window.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }

	plan := distinct.Plan()
	if plan.Operation != "Distinct" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Project" || len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Children[0].Operation != "Window" {
		t.Fatalf("unexpected pipeline plan: %#v", plan)
	}
	if consumed != 0 { t.Fatalf("pipeline construction consumed %d rows", consumed) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first row: ok=%v err=%v", ok, err) }
	id, _ := first.Field("id")
	if id.String() != "2" { t.Fatalf("first id=%s, want 2", id) }
	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second row: ok=%v err=%v", ok, err) }
	id, _ = second.Field("id")
	if id.String() != "3" { t.Fatalf("second id=%s, want 3", id) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok { t.Fatalf("EOF: ok=%v err=%v", ok, err) }
	if closed != 1 { t.Fatalf("source closes=%d, want 1", closed) }
}

func TestWindowFilterPipelinePropagatesCancellationAndClosesSource(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	closed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &pipelineCompositionIterator{rows: rows, closes: &closed}, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.TakeRowsLazy(2)
	if err != nil { t.Fatal(err) }
	filtered, err := window.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "AlwaysKeep", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	}))
	if err != nil { t.Fatal(err) }
	iterator, err := filtered.Iterate()
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(ctx))
	if ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next: ok=%v err=%v, want context.Canceled", ok, nextErr)
	}
	if closed != 1 { t.Fatalf("source closes=%d, want 1", closed) }
}

type pipelineCompositionIterator struct {
	rows []Value
	index int
	consumed *int
	closes *int
}

func (it *pipelineCompositionIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if ctx != nil {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	if it.consumed != nil {
		*it.consumed = it.index
	}
	return row, true, nil
}

func (it *pipelineCompositionIterator) Close() error {
	if it.closes != nil {
		*it.closes++
	}
	it.rows = nil
	return nil
}


func TestJoinFilterProjectDistinctCompositionAcrossTraversals(t *testing.T) {
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("one")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("two")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("three")}),
	})
	if err != nil { t.Fatal(err) }

	opened := make([]*pipelineCompositionIterator, 0, 2)
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		closeCount := new(int)
		source := &pipelineCompositionIterator{rows: append([]Value(nil), leftRows...), closes: closeCount}
		opened = append(opened, source)
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	filtered, err := joined.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "KeepIDsAboveOne",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			id, found := args[0].Field("id")
			if !found { return Value{}, ErrTypeMismatch }
			return LogicalValue(id.String() != "1"), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }
	if len(opened) != 0 { t.Fatal("composed pipeline opened its source during planning") }

	// First traversal deliberately stops after one output. The next traversal
	// must get a fresh probe iterator and still produce the complete result.
	first, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	row, ok, err := first.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first traversal first row: ok=%v err=%v", ok, err) }
	id, _ := row.Field("id")
	if id.String() != "2" { t.Fatalf("first traversal id=%s, want 2", id) }
	if err := first.Close(); err != nil { t.Fatalf("early close: %v", err) }
	if len(opened) != 1 || opened[0].closes == nil || *opened[0].closes != 1 {
		t.Fatalf("first traversal source lifecycle: opens=%d", len(opened))
	}

	result, err := distinct.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("second traversal: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("second traversal rows=%d, want 2", result.RowCount()) }
	for i, want := range []string{"2", "3"} {
		got, found := result.rows[i].Field("id")
		if !found || got.String() != want { t.Fatalf("row %d id=%v found=%v, want %s", i, got, found, want) }
	}
	if len(opened) != 2 { t.Fatalf("source opens=%d, want one per traversal", len(opened)) }
	for i, source := range opened {
		if source.closes == nil || *source.closes != 1 {
			t.Fatalf("traversal %d source close count=%v, want 1", i, source.closes)
		}
	}
}
