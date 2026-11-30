package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestAggregateNestedTableColumn(t *testing.T) {
	left, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
	})
	right, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(1)}, RecordField{Name:"label", Value:TextValue("one")}),
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(1)}, RecordField{Name:"label", Value:TextValue("uno")}),
	})
	joined, err := left.NestedJoin(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil { t.Fatal(err) }
	count := FunctionValue(&NativeFunction{
		Name:"count",
		Parameters: []NativeParameter{{Name:"table"}},
		Contextual:func(args []Value, ctx *EvaluationContext) (Value, error) {
			table, ok := args[0].Table(); if !ok { return Value{}, ErrTypeMismatch }
			n, err := table.CountRows(ctx); if err != nil { return Value{}, err }
			return NumberFromInt64(int64(n)), nil
		},
	})
	result, err := joined.AggregateTableColumn(NewEvaluationContext(), "matches", []TableAggregation{{Name:"matchCount", Function:count}})
	if err != nil { t.Fatal(err) }
	if result.RowCount() != 2 { t.Fatalf("rows = %d", result.RowCount()) }
	first, _ := result.rows[0].Field("matchCount")
	second, _ := result.rows[1].Field("matchCount")
	if first.String() != "2" || second.String() != "0" { t.Fatalf("aggregates = %s, %s", first, second) }
	if _, exists := result.rows[0].Field("matches"); exists { t.Fatal("nested table column should be replaced") }
}

func TestAggregateTableColumnMIntegration(t *testing.T) {
	left, _ := TableFromRecords([]Value{mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)})})
	right, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(1)}),
	})
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("leftTable", TableValue(left)); err != nil { t.Fatal(err) }
	if err := env.Define("rightTable", TableValue(right)); err != nil { t.Fatal(err) }
	expression := "Table.AggregateTableColumn(Table.NestedJoin(leftTable, \"id\", rightTable, \"key\", \"matches\"), \"matches\", {{\"Count\", each Table.RowCount(_)}})"
	program, diagnostics := parser.Parse(expression)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatal(err) }
	result, ok := value.Table()
	if !ok || result.RowCount() != 1 { t.Fatalf("aggregate result = %v", value) }
	count, _ := result.rows[0].Field("Count")
	if count.String() != "2" { t.Fatalf("count = %s", count) }
}
