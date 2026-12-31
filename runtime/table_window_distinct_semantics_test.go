package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableDistinctAndWindowOrderAreNotInterchangeable(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	distinctFirst, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	distinctThenTake, err := distinctFirst.TakeRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}

	takeFirst, err := source.TakeRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}
	takeThenDistinct, err := takeFirst.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}

	assertIDs := func(label string, table *Table, want []string) {
		t.Helper()
		value, readErr := table.ToRecordsWithContext(NewEvaluationContext())
		if readErr != nil {
			t.Fatalf("%s: %v", label, readErr)
		}
		rows, listErr := value.ListWithContext(NewEvaluationContext())
		if listErr != nil { t.Fatalf("%s: materialize records: %v", label, listErr) }
		if len(rows) != len(want) {
			t.Fatalf("%s: got %d rows, want %d", label, len(rows), len(want))
		}
		for i, row := range rows {
			id, found := row.Field("id")
			if !found || id.String() != want[i] {
				t.Fatalf("%s row %d id = %v, want %s", label, i, id, want[i])
			}
		}
	}

	assertIDs("Distinct -> Take(2)", distinctThenTake, []string{"1", "2"})
	assertIDs("Take(2) -> Distinct", takeThenDistinct, []string{"1"})

	firstPlan := distinctThenTake.Plan()
	if firstPlan.Operation != "Window" || firstPlan.Children[0].Operation != "Distinct" {
		t.Fatalf("Distinct -> Take plan = %#v", firstPlan)
	}
	secondPlan := takeThenDistinct.Plan()
	if secondPlan.Operation != "Distinct" || secondPlan.Children[0].Operation != "Window" {
		t.Fatalf("Take -> Distinct plan = %#v", secondPlan)
	}
}

func TestTableWindowAfterDistinctCanStopAtDistinctOutputBoundary(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &consumed}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	window, err := distinct.TakeRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}
	count, err := window.CountRows(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}
	if consumed != 3 {
		t.Fatalf("source rows consumed = %d, want 3 (duplicate plus two distinct values)", consumed)
	}
}


func TestTableDistinctAndWindowOffsetOrderAreNotInterchangeable(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	distinct, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	distinctWindow, err := distinct.SliceRowsLazy(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	window, err := source.SliceRowsLazy(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	windowDistinct, err := window.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}

	readIDs := func(table *Table) []string {
		t.Helper()
		value, readErr := table.ToRecordsWithContext(NewEvaluationContext())
		if readErr != nil {
			t.Fatal(readErr)
		}
		rows, listErr := value.ListWithContext(NewEvaluationContext())
		if listErr != nil { t.Fatalf("materialize records: %v", listErr) }
		ids := make([]string, len(rows))
		for i, row := range rows {
			id, found := row.Field("id")
			if !found {
				t.Fatalf("row %d has no id", i)
			}
			ids[i] = id.String()
		}
		return ids
	}

	gotDistinctWindow := readIDs(distinctWindow)
	if len(gotDistinctWindow) != 2 || gotDistinctWindow[0] != "2" || gotDistinctWindow[1] != "3" {
		t.Fatalf("Distinct -> Slice(1,2) = %v, want [2 3]", gotDistinctWindow)
	}
	gotWindowDistinct := readIDs(windowDistinct)
	if len(gotWindowDistinct) != 2 || gotWindowDistinct[0] != "1" || gotWindowDistinct[1] != "2" {
		t.Fatalf("Slice(1,2) -> Distinct = %v, want [1 2]", gotWindowDistinct)
	}
}


func TestWindowDistinctPropagatesSourceErrorDuringOffset(t *testing.T) {
	sourceErr := errors.New("window source failed while skipping")
	inner := &windowErrorIterator{
		rows: []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
		err: sourceErr,
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	window, err := distinct.SliceRowsLazy(2, 1)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := window.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, ok, gotErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(gotErr, sourceErr) {
		t.Fatalf("Next: ok=%v err=%v, want source error", ok, gotErr)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source close calls = %d, want 1", inner.closeCalls)
	}
}

func TestWindowDistinctPropagatesCancellationDuringOffset(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	window, err := distinct.SliceRowsLazy(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := window.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, gotErr := iterator.Next(NewEvaluationContextWithContext(ctx))
	if ok || !errors.Is(gotErr, context.Canceled) {
		t.Fatalf("Next: ok=%v err=%v, want context.Canceled", ok, gotErr)
	}
}

func TestAdjacentWindowCompositionRejectsOffsetOverflow(t *testing.T) {
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	maxInt := int(^uint(0) >> 1)
	first, err := source.SliceRowsLazy(maxInt, -1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.SliceRowsLazy(1, -1); err == nil {
		t.Fatal("expected combined offset overflow")
	}
}

type windowErrorIterator struct {
	rows []Value
	index int
	err error
	closeCalls int
}

func (it *windowErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index < len(it.rows) {
		row := it.rows[it.index]
		it.index++
		return row, true, nil
	}
	return Value{}, false, it.err
}

func (it *windowErrorIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *windowErrorIterator) tableIteratorCleanupPending() bool { return false }
