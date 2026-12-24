package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestTableLastNRowsLazyUsesBoundedRepeatableRing(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(4)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(5)}),
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }
	last, err := source.LastNRowsLazy(3)
	if err != nil { t.Fatal(err) }
	if opens != 0 { t.Fatal("LastN opened source during planning") }
	if last.Plan().Operation != "LastN" { t.Fatalf("plan = %#v", last.Plan()) }
	for pass := 0; pass < 2; pass++ {
		materialized, materializeErr := last.Materialize(NewEvaluationContext(), 0)
		if materializeErr != nil { t.Fatal(materializeErr) }
		got := materialized.Rows()
		if len(got) != 3 { t.Fatalf("pass %d row count = %d", pass, len(got)) }
		for i, want := range []int64{3,4,5} {
			value, _ := got[i].Field("id")
			number, _ := value.Number()
			if number.Num().Int64() != want { t.Fatalf("pass %d row %d = %s, want %d", pass, i, number.RatString(), want) }
		}
	}
	if opens != 2 { t.Fatalf("source opened %d times, want 2", opens) }
}

func TestTableLastNRowsLazyHandlesEmptyAndZero(t *testing.T) {
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }
	zero, err := source.LastNRowsLazy(0)
	if err != nil { t.Fatal(err) }
	if count, err := zero.CountRows(NewEvaluationContext()); err != nil || count != 0 { t.Fatalf("zero LastN = %d, %v", count, err) }
	if opens != 0 { t.Fatal("zero LastN opened source") }
	all, err := source.LastNRowsLazy(4)
	if err != nil { t.Fatal(err) }
	if count, err := all.CountRows(NewEvaluationContext()); err != nil || count != 0 { t.Fatalf("empty LastN = %d, %v", count, err) }
	if opens != 1 { t.Fatalf("source opened %d times, want 1", opens) }
	if _, err := source.LastNRowsLazy(-1); err == nil { t.Fatal("negative LastN count should fail") }
}

func TestStandardLibraryTableFirstSkipAndLastN(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(4)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(5)}),
	})
	if err != nil { t.Fatal(err) }
	for _, tc := range []struct{ expression string; want []int64 }{
		{`Table.FirstN(source, 2)`, []int64{1,2}},
		{`Table.Skip(source, 3)`, []int64{4,5}},
		{`Table.LastN(source, 2)`, []int64{4,5}},
		{`Table.LastN(source, 0)`, []int64{}},
	} {
		result := evaluateTableExpression(t, tc.expression, source)
		materialized, materializeErr := result.Materialize(NewEvaluationContext(), 0)
		if materializeErr != nil { t.Fatalf("%s: %v", tc.expression, materializeErr) }
		got := materialized.Rows()
		if len(got) != len(tc.want) { t.Fatalf("%s rows=%d want=%d", tc.expression, len(got), len(tc.want)) }
		for i, want := range tc.want {
			value, _ := got[i].Field("id")
			number, _ := value.Number()
			if number.Num().Int64() != want { t.Errorf("%s row %d=%s want=%d", tc.expression, i, number.RatString(), want) }
		}
	}
}

func TestStandardLibraryTableWindowRejectsInvalidCounts(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	for _, expression := range []string{
		`Table.FirstN(source, -1)`,
		`Table.Skip(source, 1.5)`,
		`Table.LastN(source, "2")`,
		`Table.LastN(source, 9223372036854775808)`,
	} {
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if err := env.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
		program, diagnostics := parser.Parse(expression)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", expression, diagnostics) }
		if _, evalErr := NewEvaluator().Evaluate(program.Expression, env); evalErr == nil {
			t.Errorf("%s: expected validation error", expression)
		}
	}
}

func TestStandardLibraryTableFirstAndSkipNPredicateForms(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(4)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(5)}),
	})
	if err != nil { t.Fatal(err) }
	for _, tc := range []struct{ expression string; want []int64 }{
		{`Table.FirstN(source, each [id] < 4)`, []int64{1,2,3}},
		{`Table.Skip(source, each [id] < 3)`, []int64{3,4,5}},
	} {
		result := evaluateTableExpression(t, tc.expression, source)
		materialized, materializeErr := result.Materialize(NewEvaluationContext(), 0)
		if materializeErr != nil { t.Fatalf("%s: %v", tc.expression, materializeErr) }
		got := materialized.Rows()
		if len(got) != len(tc.want) { t.Fatalf("%s rows=%d want=%d", tc.expression, len(got), len(tc.want)) }
		for i, want := range tc.want {
			value, _ := got[i].Field("id")
			number, _ := value.Number()
			if number.Num().Int64() != want { t.Errorf("%s row %d=%s want=%d", tc.expression, i, number.RatString(), want) }
		}
	}
}


func TestTableLastNRowsEagerCompatibilityAndPlan(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id", Optional:true}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(4)}),
	})
	if err != nil { t.Fatal(err) }
	result, err := source.LastNRows(nil, 2)
	if err != nil { t.Fatal(err) }
	if result.Plan().Operation != "LastN" || result.Plan().Details != "count=2; bounded ring buffer" {
		t.Fatalf("unexpected plan: %#v", result.Plan())
	}
	if len(result.Columns()) != 1 || !result.Columns()[0].Optional {
		t.Fatalf("optional schema metadata was not preserved: %#v", result.Columns())
	}
	rows := result.Rows()
	if len(rows) != 2 { t.Fatalf("rows = %d, want 2", len(rows)) }
	for i, want := range []int64{3,4} {
		value, _ := rows[i].Field("id")
		number, _ := value.Number()
		if number.Num().Int64() != want { t.Fatalf("row %d = %s, want %d", i, number.RatString(), want) }
	}
	if _, err := source.LastNRows(nil, -1); err == nil { t.Fatal("negative count should fail") }
}


func TestTableConditionWindowEagerCompatibilityAndPlan(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id", Optional:true}}, []Value{
		retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4), retryTestRow(5),
	})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "idBelow3",
		Parameters: []NativeParameter{{Name:"row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			id, ok := args[0].Field("id")
			if !ok { return Value{}, fmt.Errorf("missing id") }
			n, ok := id.Number()
			if !ok { return Value{}, fmt.Errorf("id is not numeric") }
			return LogicalValue(n.Num().Int64() < 3), nil
		},
	})
	for _, tc := range []struct {
		name string
		call func() (*Table, error)
		operation string
		want []int64
	}{
		{"FirstNByCondition", func() (*Table,error) { return source.FirstNRowsByCondition(nil,predicate) }, "FirstNByCondition", []int64{1,2}},
		{"SkipByCondition", func() (*Table,error) { return source.SkipRowsByCondition(nil,predicate) }, "SkipByCondition", []int64{3,4,5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, callErr := tc.call()
			if callErr != nil { t.Fatal(callErr) }
			if result.Plan().Operation != tc.operation || result.Plan().Details != "predicate boundary; materialized" {
				t.Fatalf("unexpected plan: %#v", result.Plan())
			}
			if len(result.Columns()) != 1 || !result.Columns()[0].Optional { t.Fatalf("optional schema lost: %#v", result.Columns()) }
			rows := result.Rows()
			if len(rows) != len(tc.want) { t.Fatalf("rows=%d want=%d", len(rows),len(tc.want)) }
			for i,want := range tc.want {
				id,_ := rows[i].Field("id")
				n,_ := id.Number()
				if n.Num().Int64()!=want { t.Fatalf("row %d=%s want=%d",i,n.RatString(),want) }
			}
		})
	}
	if _, err := source.FirstNRowsByCondition(nil, NumberFromInt64(1)); err == nil { t.Fatal("non-function predicate should fail") }
	if _, err := (*Table)(nil).SkipRowsByCondition(nil, predicate); err == nil { t.Fatal("nil table should fail") }
}


type lastNCountingIterator struct {
	rows []Value
	index int
	closeCalls int
}

func (it *lastNCountingIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *lastNCountingIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *lastNCountingIterator) tableIteratorCleanupPending() bool { return false }

// The fixture rows are immutable records already constructed for the declared
// table schema; do not charge the source validator for rebuilding its index.
func (it *lastNCountingIterator) tableRowsAlreadyNormalized() {}

func TestTableLastNEnforcesRetainedBufferByteBudget(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	iterator := &lastNCountingIterator{rows: rows}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	last, err := source.LastNRowsLazy(2)
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 10, 24)
	result, err := last.Iterate()
	if err != nil { t.Fatal(err) }
	_, _, err = result.Next(ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("LastN error = %v; want byte budget limit", err)
	}
	if got := ctx.BytesConsumed(); got != 24 {
		t.Fatalf("retained bytes after partial buffer = %d; want 24", got)
	}
	if iterator.closeCalls != 0 {
		t.Fatalf("source close calls = %d; budget failure is retryable and must leave it open", iterator.closeCalls)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 10, 48)
	first, ok, err := result.Next(retryContext)
	if err != nil || !ok { t.Fatalf("retry first Next = ok:%t err:%v", ok, err) }
	if id, _ := first.Field("id"); id.String() != "1" { t.Fatalf("retry first row id = %v; want 1", id) }
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("old context retained bytes after retry = %d; want 0", got)
	}
	if got := retryContext.BytesConsumed(); got != 48 {
		t.Fatalf("retry context buffer bytes = %d; want 48", got)
	}
	second, ok, err := result.Next(retryContext)
	if err != nil || !ok { t.Fatalf("retry second Next = ok:%t err:%v", ok, err) }
	if id, _ := second.Field("id"); id.String() != "2" { t.Fatalf("retry second row id = %v; want 2", id) }
	if got := retryContext.BytesConsumed(); got != 0 {
		t.Fatalf("retry context retained bytes after draining buffer = %d; want 0", got)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("source close calls after retry = %d; want 1", iterator.closeCalls)
	}
}
func TestTableLastNReleasesBufferBudgetAsRowsAreEmitted(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source, err := NewTable([]TableColumn{{Name: "id"}}, rows)
	if err != nil { t.Fatal(err) }
	last, err := source.LastNRowsLazy(2)
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 10, 48)
	iterator, err := last.Iterate()
	if err != nil { t.Fatal(err) }
	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("first Next = ok:%t err:%v", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 48 {
		t.Fatalf("bytes while ring backing storage is retained = %d; want 48", got)
	}
	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("second Next = ok:%t err:%v", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after draining buffer = %d; want 0", got)
	}
}

func TestTableLastNChecksCancellationBeforeAdvancingHostIterator(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	sourceIterator := &lastNCountingIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	last, err := source.LastNRowsLazy(1)
	if err != nil { t.Fatal(err) }
	iterator, err := last.Iterate()
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	ctx := NewEvaluationContextWithContext(host)
	cancel()
	_, _, err = iterator.Next(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Next error = %v; want context canceled", err)
	}
	if sourceIterator.index != 0 {
		t.Fatalf("source advanced %d rows after cancellation; want 0", sourceIterator.index)
	}
	if sourceIterator.closeCalls != 0 {
		t.Fatalf("source close calls = %d; transient cancellation must leave it open", sourceIterator.closeCalls)
	}
	rowValue, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry after cancellation = ok:%t err:%v", ok, err)
	}
	if id, _ := rowValue.Field("id"); id.String() != "1" {
		t.Fatalf("retry row id = %v; want 1", id)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source close calls after retry = %d; want 1", sourceIterator.closeCalls)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source close calls after explicit close = %d; want 1", sourceIterator.closeCalls)
	}
}
