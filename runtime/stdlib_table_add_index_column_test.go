package runtime

import (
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
}

func TestStandardLibraryTableAddIndexColumnExposesLineageAndDerivedColumnStatus(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "label", TypeName: "text"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("one")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := evaluateTableExpression(t, `Table.AddIndexColumn(source, "row_number", 1, 1)`, source)

	graph, err := result.TraceTableLineageGraph()
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("lineage graph validation: %v", err)
	}
	dependencies := graph.DependencyMatrix()
	if len(dependencies) != 3 {
		t.Fatalf("dependency matrix = %#v", dependencies)
	}
	for i, name := range []string{"id", "label"} {
		if dependencies[i].OutputName != name || len(dependencies[i].SourceColumns) != 1 ||
			dependencies[i].SourceColumns[0] != name || dependencies[i].Unresolved {
			t.Errorf("dependency[%d] = %#v; want direct source %q", i, dependencies[i], name)
		}
	}
	indexDependency := dependencies[2]
	if indexDependency.OutputName != "row_number" || len(indexDependency.SourceColumns) != 0 || !indexDependency.Unresolved {
		t.Fatalf("generated index dependency = %#v; want unresolved row-derived value without a field source", indexDependency)
	}

	indexLineage, err := result.TraceColumnLineage("row_number")
	if err != nil {
		t.Fatal(err)
	}
	if len(indexLineage) != 0 {
		t.Fatalf("generated index lineage = %#v; want no fabricated field mapping", indexLineage)
	}
	idLineage, err := result.TraceColumnLineage("id")
	if err != nil {
		t.Fatalf("pass-through id lineage: %v", err)
	}
	if len(idLineage) != 1 || idLineage[0].OutputName != "id" || idLineage[0].SourceName != "id" {
		t.Fatalf("pass-through id lineage = %#v", idLineage)
	}
}
