package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestAggregateNestedTableColumn(t *testing.T) {
	left, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	right, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("one")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("uno")}),
	})
	joined, err := left.NestedJoin(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil {
		t.Fatal(err)
	}
	count := FunctionValue(&NativeFunction{
		Name:       "count",
		Parameters: []NativeParameter{{Name: "table"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			table, ok := args[0].Table()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			n, err := table.CountRows(ctx)
			if err != nil {
				return Value{}, err
			}
			return NumberFromInt64(int64(n)), nil
		},
	})
	result, err := joined.AggregateTableColumn(NewEvaluationContext(), "matches", []TableAggregation{{Name: "matchCount", Function: count}})
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 2 {
		t.Fatalf("rows = %d", result.RowCount())
	}
	first, _ := result.rows[0].Field("matchCount")
	second, _ := result.rows[1].Field("matchCount")
	if first.String() != "2" || second.String() != "0" {
		t.Fatalf("aggregates = %s, %s", first, second)
	}
	if _, exists := result.rows[0].Field("matches"); exists {
		t.Fatal("nested table column should be replaced")
	}
}

func TestAggregateTableColumnMIntegration(t *testing.T) {
	left, _ := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})})
	right, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("leftTable", TableValue(left)); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("rightTable", TableValue(right)); err != nil {
		t.Fatal(err)
	}
	expression := "Table.AggregateTableColumn(Table.NestedJoin(leftTable, \"id\", rightTable, \"key\", \"matches\"), \"matches\", {{\"Count\", each Table.RowCount(_)}})"
	program, diagnostics := parser.Parse(expression)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatal(err)
	}
	result, ok := value.Table()
	if !ok || result.RowCount() != 1 {
		t.Fatalf("aggregate result = %v", value)
	}
	count, _ := result.rows[0].Field("Count")
	if count.String() != "2" {
		t.Fatalf("count = %s", count)
	}
}

func TestAggregateTableColumnNormalizesStructuralResultSchema(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(3)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	nestedRow := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "value", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &nestedRow}
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "nested", TypeName: nestedType.String(), Type: &nestedType}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "nested", Value: TableValue(nested)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	count := FunctionValue(&NativeFunction{
		Name:       "count",
		Parameters: []NativeParameter{{Name: "table"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			table, ok := args[0].Table()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			n, countErr := table.CountRows(ctx)
			if countErr != nil {
				return Value{}, countErr
			}
			return NumberFromInt64(int64(n)), nil
		},
	})
	result, err := source.AggregateTableColumn(NewEvaluationContext(), "nested", []TableAggregation{
		{Name: "count", Function: count, Type: &number},
		{Name: "staleName", Function: count, TypeName: "stale", Type: &number},
	})
	if err != nil {
		t.Fatal(err)
	}
	columns := result.Columns()
	countIndex := tableColumnIndex(columns, "count")
	if countIndex < 0 || columns[countIndex].Type == nil || columns[countIndex].TypeName != "number" {
		t.Fatalf("derived TypeName metadata = %#v", columns)
	}
	staleIndex := tableColumnIndex(columns, "staleName")
	if staleIndex < 0 || columns[staleIndex].Type == nil || columns[staleIndex].TypeName != "number" {
		t.Fatalf("stale TypeName metadata = %#v", columns)
	}
}

func TestAggregateTableColumnRollsBackTemporaryWorkingSetAfterTransientFailure(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(9)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	lazyNested := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
		{Name: "nested", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return TableValue(nested), nil
		})},
	})
	source := &Table{columns: []TableColumn{{Name: "id"}, {Name: "nested"}}, rows: []Value{lazyNested}}
	count := FunctionValue(&NativeFunction{
		Name:       "count",
		Parameters: []NativeParameter{{Name: "table"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			table, ok := args[0].Table()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			n, err := table.CountRows(ctx)
			if err != nil {
				return Value{}, err
			}
			return NumberFromInt64(int64(n)), nil
		},
	})
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, err := source.AggregateTableColumn(ctx, "nested", []TableAggregation{{Name: "count", Function: count}}); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first AggregateTableColumn error = %v; want transient nested-field error", err)
	}
	// AggregateTableColumn's materialized input snapshot and temporary
	// construction working set are both invocation-local. A transient lazy
	// field failure must roll both back; the source table remains the retry
	// checkpoint and owns the original lazy thunk.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed AggregateTableColumn = %d; want all invocation-local reservations released", got)
	}
	result, err := source.AggregateTableColumn(ctx, "nested", []TableAggregation{{Name: "count", Function: count}})
	if err != nil {
		t.Fatalf("same-context AggregateTableColumn retry: %v", err)
	}
	if result.RowCount() != 1 {
		t.Fatalf("result rows = %d; want 1", result.RowCount())
	}
	if id, ok := result.rows[0].Field("id"); !ok || id.String() != "1" {
		t.Fatalf("retried aggregate output id = %v, present=%t; want 1", id, ok)
	}
	if calls != 2 {
		t.Fatalf("nested field evaluations = %d; want 2", calls)
	}
}
