package runtime

import (
	"math"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evaluateTableExpression(t *testing.T, expression string, source *Table) *Table {
	t.Helper()
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
	if err := environment.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(expression)
	if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", expression, diagnostics) }
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil { t.Fatalf("evaluate %q: %v", expression, err) }
	table, ok := value.Table()
	if !ok || table == nil { t.Fatalf("expression %q returned %v, want table", expression, value.Kind()) }
	return table
}

func TestStandardLibraryTableAddIndexColumn(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"value", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"value", Value:TextValue("b")}),
		mustRecord(t, RecordField{Name:"value", Value:TextValue("c")}),
	}
	opened := 0
	source, err := NewLazyTable([]TableColumn{{Name:"value", TypeName:"text"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }

	result := evaluateTableExpression(t, `Table.AddIndexColumn(source, "row_id", 10, 5)`, source)
	if opened != 0 { t.Fatalf("planning opened source %d times", opened) }
	if got := result.ColumnNames(); len(got) != 2 || got[1] != "row_id" { t.Fatalf("columns = %v", got) }
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	want := []int64{10, 15, 20}
	for i, row := range materialized.Rows() {
		value, found := row.Field("row_id")
		number, numberOK := value.Number()
		if !found || !numberOK || !number.IsInt() || number.Num().Int64() != want[i] {
			t.Fatalf("row %d index = %v, want %d", i, value, want[i])
		}
	}
	if opened != 1 { t.Fatalf("source opened %d times, want 1", opened) }
}

func TestStandardLibraryTableAddIndexColumnDefaultsAndNegativeStep(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(3)}),
	})
	if err != nil { t.Fatal(err) }

	defaults := evaluateTableExpression(t, `Table.AddIndexColumn(source, "index")`, source)
	defaultRows, err := defaults.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	for i, row := range defaultRows.Rows() {
		value, _ := row.Field("index")
		number, _ := value.Number()
		if number.Num().Int64() != int64(i) { t.Fatalf("default index %d = %s", i, number.RatString()) }
	}

	negative := evaluateTableExpression(t, `Table.AddIndexColumn(source, "reverse", 5, -2)`, source)
	negativeRows, err := negative.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	want := []int64{5, 3, 1}
	for i, row := range negativeRows.Rows() {
		value, _ := row.Field("reverse")
		number, _ := value.Number()
		if number.Num().Int64() != want[i] { t.Fatalf("negative index %d = %s, want %d", i, number.RatString(), want[i]) }
	}
}

func TestStandardLibraryTableAddIndexColumnRejectsInvalidArguments(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }

	for _, expression := range []string{
		`Table.AddIndexColumn(source, "id")`,
		`Table.AddIndexColumn(source, "index", 1.5)`,
		`Table.AddIndexColumn(source, "index", 0, 0.5)`,
		`Table.AddIndexColumn(source, "index", 9223372036854775808)`,
	} {
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if err := environment.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
		program, diagnostics := parser.Parse(expression)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", expression, diagnostics) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%q: expected validation error", expression)
		}
	}

	overflowSource, err := NewTable([]TableColumn{{Name:"id"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	overflow := evaluateTableExpression(t, `Table.AddIndexColumn(source, "index", 9223372036854775807, 1)`, overflowSource)
	if _, err := overflow.Materialize(NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected int64 overflow while generating index")
	}
	_ = math.MaxInt64
}
