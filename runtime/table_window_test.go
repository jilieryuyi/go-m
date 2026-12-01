package runtime

import "testing"

func TestTableSliceRowsLazyConsumesOnlyRequestedWindow(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}),
	}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	window, err := source.SliceRowsLazy(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 0 {
		t.Fatal("window opened source before consumption")
	}
	ctx := NewEvaluationContext()
	got, err := window.ToRecordsWithContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	items, _ := got.List()
	if len(items) != 2 {
		t.Fatalf("window length = %d", len(items))
	}
	first, _ := items[0].Field("id")
	second, _ := items[1].Field("id")
	if first.String() != "2" || second.String() != "3" {
		t.Fatalf("window values = %s, %s", first, second)
	}
	if ctx.RowsConsumed() != 5 {
		// Four source rows (one skipped plus two emitted plus one lookahead)
		// and two output rows pass through their respective validators.
		t.Fatalf("consumed rows = %d, want 5", ctx.RowsConsumed())
	}
	if factoryCalls != 1 {
		t.Fatalf("factory calls = %d, want 1", factoryCalls)
	}
}

func TestTableTakeSkipLazyAndEmptyWindow(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	taken, err := source.TakeRowsLazy(1)
	if err != nil {
		t.Fatal(err)
	}
	count, err := taken.CountRows(NewEvaluationContext())
	if err != nil || count != 1 {
		t.Fatalf("take count = %d, %v", count, err)
	}
	skipped, err := source.SkipRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}
	values, err := skipped.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	items, _ := values.List()
	if len(items) != 1 {
		t.Fatalf("skip result length = %d", len(items))
	}
	last, _ := items[0].Field("id")
	if last.String() != "3" {
		t.Fatalf("skip result = %s", last)
	}
	empty, err := source.TakeRowsLazy(0)
	if err != nil {
		t.Fatal(err)
	}
	before := factoryCalls
	if count, err := empty.CountRows(NewEvaluationContext()); err != nil || count != 0 {
		t.Fatalf("empty take = %d, %v", count, err)
	}
	if factoryCalls != before {
		t.Fatal("zero-row window opened its source")
	}
}

func TestTableSliceRowsLazyValidationAndRepeatability(t *testing.T) {
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.SliceRowsLazy(-1, 1); err == nil {
		t.Fatal("expected negative offset error")
	}
	if _, err := source.SliceRowsLazy(0, -2); err == nil {
		t.Fatal("expected invalid limit error")
	}
	window, err := source.SliceRowsLazy(1, -1)
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		count, err := window.CountRows(NewEvaluationContext())
		if err != nil || count != 1 {
			t.Fatalf("pass %d count = %d, %v", pass, count, err)
		}
	}
}
