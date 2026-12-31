package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestRemoveLastNUsesBoundedLookBehindAndPreservesOrder(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4), retryTestRow(5)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveLastNRowsLazy(2)
	if err != nil { t.Fatal(err) }
	if opens != 0 { t.Fatal("RemoveLastN opened source during planning") }
	if result.Plan().Operation != "RemoveLastN" { t.Fatalf("plan = %#v", result.Plan()) }
	for pass := 0; pass < 2; pass++ {
		materialized, err := result.Materialize(NewEvaluationContext(), 0)
		if err != nil { t.Fatal(err) }
		got := materialized.Rows()
		if len(got) != 3 { t.Fatalf("pass %d row count = %d, want 3", pass, len(got)) }
		for i, want := range []int64{1,2,3} {
			value, _ := got[i].Field("id")
			number, _ := value.Number()
			if number.Num().Int64() != want { t.Fatalf("pass %d row %d = %s, want %d", pass, i, number.RatString(), want) }
		}
	}
	if opens != 2 { t.Fatalf("source opened %d times, want 2", opens) }
}

func TestRemoveLastNHandlesZeroLargeAndEmptyWindows(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{retryTestRow(1), retryTestRow(2)})
	if err != nil { t.Fatal(err) }
	for _, tc := range []struct{ count, want int }{{0,2},{1,1},{2,0},{9,0}} {
		result, err := source.RemoveLastNRowsLazy(tc.count)
		if err != nil { t.Fatal(err) }
		count, err := result.CountRows(NewEvaluationContext())
		if err != nil || int(count) != tc.want { t.Fatalf("RemoveLastN(%d) count=%d err=%v want=%d", tc.count, count, err, tc.want) }
	}
	if _, err := source.RemoveLastNRowsLazy(-1); err == nil { t.Fatal("negative count should fail") }
}

func TestRemoveLastNResumesAfterTransientReadError(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows:rows}
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveLastNRowsLazy(2)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next: ok=%v err=%v, want cancellation", ok, err)
	}
	for i, want := range []int64{1,2} {
		row := nextRetryTestRow(t, iterator)
		value, _ := row.Field("id")
		number, _ := value.Number()
		if number.Num().Int64() != want { t.Fatalf("row %d = %s, want %d", i, number.RatString(), want) }
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("terminal Next: ok=%v err=%v, want EOF", ok, err)
	}
	if !sourceIterator.closed { t.Fatal("source was not closed after EOF") }
}

func TestStandardLibraryTableRemoveFirstAndLastN(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{
		retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4), retryTestRow(5),
	})
	if err != nil { t.Fatal(err) }
	for _, tc := range []struct{ expression string; want []int64 }{
		{`Table.RemoveFirstN(source, 2)`, []int64{3,4,5}},
		{`Table.RemoveFirstN(source, each [id] < 3)`, []int64{3,4,5}},
		{`Table.RemoveLastN(source, 2)`, []int64{1,2,3}},
		{`Table.RemoveLastN(source, 0)`, []int64{1,2,3,4,5}},
	} {
		result := evaluateTableExpression(t, tc.expression, source)
		materialized, err := result.Materialize(NewEvaluationContext(), 0)
		if err != nil { t.Fatalf("%s: %v", tc.expression, err) }
		got := materialized.Rows()
		if len(got) != len(tc.want) { t.Fatalf("%s rows=%d want=%d", tc.expression, len(got), len(tc.want)) }
		for i, want := range tc.want {
			value, _ := got[i].Field("id")
			number, _ := value.Number()
			if number.Num().Int64() != want { t.Errorf("%s row %d = %s, want %d", tc.expression, i, number.RatString(), want) }
		}
	}
}


func TestRemoveLastNRowsEagerCompatibilityAndPlan(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id", Optional:true}}, []Value{
		retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4),
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveLastNRows(NewEvaluationContext(), 2)
	if err != nil { t.Fatal(err) }
	if result.Plan().Operation != "RemoveLastN" {
		t.Fatalf("plan operation = %q, want RemoveLastN", result.Plan().Operation)
	}
	if result.Plan().Details != "count=2; bounded look-behind buffer" {
		t.Fatalf("plan details = %q", result.Plan().Details)
	}
	if len(result.Columns()) != 1 || !result.Columns()[0].Optional {
		t.Fatalf("optional schema metadata was not preserved: %#v", result.Columns())
	}
	rows := result.Rows()
	if len(rows) != 2 { t.Fatalf("rows = %d, want 2", len(rows)) }
	for i, want := range []int64{1,2} {
		value, _ := rows[i].Field("id")
		number, _ := value.Number()
		if number.Num().Int64() != want { t.Fatalf("row %d = %s, want %d", i, number.RatString(), want) }
	}
	if _, err := source.RemoveLastNRows(nil, -1); err == nil {
		t.Fatal("negative count should fail")
	}
}


func TestRemoveFirstNRowsEagerCompatibilityAndPlan(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{
		retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4),
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveFirstNRows(nil, 2)
	if err != nil { t.Fatal(err) }
	if result.Plan().Operation != "RemoveFirstN" || result.Plan().Details != "count=2" {
		t.Fatalf("unexpected plan: %#v", result.Plan())
	}
	rows := result.Rows()
	if len(rows) != 2 { t.Fatalf("rows = %d, want 2", len(rows)) }
	for i, want := range []int64{3,4} {
		value, _ := rows[i].Field("id")
		number, _ := value.Number()
		if number.Num().Int64() != want { t.Fatalf("row %d = %s, want %d", i, number.RatString(), want) }
	}
	if _, err := source.RemoveFirstNRows(nil, -1); err == nil {
		t.Fatal("negative count should fail")
	}
}
