package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTablePivot(t *testing.T) {
	source := `Table.ToRecords(Table.Pivot(
		Table.FromRecords({
			[key = "x", attribute = "a", value = 1],
			[key = "x", attribute = "c", value = 3],
			[key = "y", attribute = "a", value = 2],
			[key = "y", attribute = "b", value = 4]
		}),
		{"a", "b", "c"},
		"attribute",
		"value"
	))`
	want := `{[key = "x", a = 1, b = null, c = 3], [key = "y", a = 2, b = 4, c = null]}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("pivot = %s, want %s", got, want)
	}
}

func TestStandardLibraryTablePivotAggregatesDuplicateCells(t *testing.T) {
	source := `Table.ToRecords(Table.Pivot(
		Table.FromRecords({
			[key = "x", attribute = "a", value = 1],
			[key = "x", attribute = "c", value = 3],
			[key = "x", attribute = "c", value = 5],
			[key = "y", attribute = "a", value = 2],
			[key = "y", attribute = "b", value = 4]
		}),
		{"a", "b", "c"},
		"attribute",
		"value",
		List.Max
	))`
	want := `{[key = "x", a = 1, b = null, c = 5], [key = "y", a = 2, b = 4, c = null]}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("aggregated pivot = %s, want %s", got, want)
	}
}

func TestStandardLibraryTablePivotWithoutKeyColumns(t *testing.T) {
	source := `Table.ToRecords(Table.Pivot(
		Table.FromRecords({[attribute = "a", value = 1], [attribute = "b", value = 2]}),
		{"a", "b"},
		"attribute",
		"value"
	))`
	want := `{[a = 1, b = 2]}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("keyless pivot = %s, want %s", got, want)
	}
}

func TestTablePivotRejectsInvalidInputs(t *testing.T) {
	for _, source := range []string{
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1]}), {"a", "a"}, "attribute", "value")`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1]}), {"a"}, "missing", "value")`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1]}), {"a"}, "attribute", "missing")`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1]}), {"a"}, "attribute", "value", 42)`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1], [key = 1, attribute = "a", value = 2]}), {"a"}, "attribute", "value")`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "other", value = 1]}), {"a"}, "attribute", "value")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestTablePivotPreservesSourceAndPlan(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name:"key", TypeName:"text"}, {Name:"attribute", TypeName:"text"}, {Name:"value", TypeName:"number"}},
		[]Value{
			mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}, RecordField{Name:"attribute", Value:TextValue("a")}, RecordField{Name:"value", Value:NumberFromInt64(1)}),
		},
	)
	if err != nil { t.Fatal(err) }
	result, err := source.Pivot(NewEvaluationContext(), []Value{TextValue("a")}, "attribute", "value", NullValue())
	if err != nil { t.Fatal(err) }
	if source.RowCount() != 1 || result.RowCount() != 1 { t.Fatalf("source/result rows = %d/%d", source.RowCount(), result.RowCount()) }
	if result.Plan().Operation != "Pivot" { t.Fatalf("plan operation = %q", result.Plan().Operation) }
	if got := result.ColumnNames(); len(got) != 2 || got[0] != "key" || got[1] != "a" { t.Fatalf("pivot columns = %v", got) }
}


func TestStandardLibraryTablePivotPreservesAggregationEncounterOrder(t *testing.T) {
	last := `Table.ToRecords(Table.Pivot(Table.FromRecords({[key = "x", attribute = "a", value = 10], [key = "x", attribute = "a", value = 20], [key = "x", attribute = "a", value = 30]}), {"a"}, "attribute", "value", List.Last))`
	if got, want := evalWithStandardLibrary(t, last).String(), `{[key = "x", a = 30]}`; got != want { t.Fatalf("List.Last aggregation = %s, want %s", got, want) }
	first := `Table.ToRecords(Table.Pivot(Table.FromRecords({[key = "x", attribute = "a", value = 10], [key = "x", attribute = "a", value = 20], [key = "x", attribute = "a", value = 30]}), {"a"}, "attribute", "value", List.First))`
	if got, want := evalWithStandardLibrary(t, first).String(), `{[key = "x", a = 10]}`; got != want { t.Fatalf("List.First aggregation = %s, want %s", got, want) }
}

func TestStandardLibraryTablePivotKeepsNullCellValues(t *testing.T) {
	source := `Table.ToRecords(Table.Pivot(Table.FromRecords({[key = "x", attribute = "a", value = null], [key = "x", attribute = "b", value = 2]}), {"a", "b"}, "attribute", "value"))`
	if got, want := evalWithStandardLibrary(t, source).String(), `{[key = "x", a = null, b = 2]}`; got != want { t.Fatalf("pivot with null cell = %s, want %s", got, want) }
}

func TestStandardLibraryTablePivotRejectsNonTextAttributeAndNullAttribute(t *testing.T) {
	for _, source := range []string{`Table.Pivot(Table.FromRecords({[key = 1, attribute = 1, value = 2]}), {"1"}, "attribute", "value")`, `Table.Pivot(Table.FromRecords({[key = 1, attribute = null, value = 2]}), {"a"}, "attribute", "value")`} {
		program, diagnostics := parser.Parse(source); if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil); if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Errorf("%s: expected error", source) }
	}
}
