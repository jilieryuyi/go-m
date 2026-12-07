package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableRemoveMatchingRows(t *testing.T) {
	tests := []struct{ source, want string }{
		{
			`Table.ToRecords(Table.RemoveMatchingRows(Table.FromRecords({[a = 1, b = 2], [a = 3, b = 4], [a = 1, b = 6]}), {[a = 1]}, "a"))`,
			`{[a = 3, b = 4]}`,
		},
		{
			`Table.ToRecords(Table.RemoveMatchingRows(Table.FromRecords({[a = 1, b = 2], [a = 1, b = 2], [a = 2, b = 3]}), {[a = 1, b = 2]}))`,
			`{[a = 2, b = 3]}`,
		},
		{
			`Table.ToRecords(Table.RemoveMatchingRows(Table.FromRecords({[a = 1, b = 2], [a = 1, b = 3], [a = 2, b = 2]}), {[a = 1]}, {"a"}))`,
			`{[a = 2, b = 2]}`,
		},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableReplaceMatchingRows(t *testing.T) {
	source := `Table.ToRecords(Table.ReplaceMatchingRows(
		Table.FromRecords({[a = 1, b = 2], [a = 2, b = 3], [a = 1, b = 2]}),
		{
			{[a = 1, b = 2], [a = -1, b = -2]},
			{[a = 2, b = 3], [a = -2, b = -3]}
		}
	))`
	want := `{[a = -1, b = -2], [a = -2, b = -3], [a = -1, b = -2]}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("replacement = %s, want %s", got, want)
	}
}

func TestMatchingRowsRejectInvalidInputs(t *testing.T) {
	for _, source := range []string{
		`Table.RemoveMatchingRows(Table.FromRecords({[a = 1]}), {[b = 1]})`,
		`Table.RemoveMatchingRows(Table.FromRecords({[a = 1]}), {[a = 1]}, {})`,
		`Table.ReplaceMatchingRows(Table.FromRecords({[a = 1]}), {{[a = 1]}})`,
		`Table.ReplaceMatchingRows(Table.FromRecords({[a = 1]}), {{{[a = 1]}, {[a = 2]}}})`,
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

func TestMatchingRowsPreserveSchemaAndSource(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "optional", Optional: true}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveMatchingRows(NewEvaluationContext(), []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	}, NullValue())
	if err != nil { t.Fatal(err) }
	if source.RowCount() != 1 || result.RowCount() != 0 { t.Fatalf("source/result rows = %d/%d", source.RowCount(), result.RowCount()) }
	if len(result.Columns()) != 2 || !result.Columns()[1].Optional { t.Fatalf("schema metadata lost: %#v", result.Columns()) }
	if result.Plan().Operation != "RemoveMatchingRows" { t.Fatalf("plan operation = %q", result.Plan().Operation) }
}

func TestStandardLibraryMatchingRowsWithComparer(t *testing.T) {
	remove := `Table.ToRecords(Table.RemoveMatchingRows(
		Table.FromRecords({[id = 1, label = "a"], [id = 2, label = "b"], [id = 3, label = "c"]}),
		{[id = 2]},
		(x, y) => x[id] = y[id]
	))`
	if got, want := evalWithStandardLibrary(t, remove).String(), `{[id = 1, label = "a"], [id = 3, label = "c"]}`; got != want {
		t.Fatalf("remove with comparer = %s, want %s", got, want)
	}
	replace := `Table.ToRecords(Table.ReplaceMatchingRows(
		Table.FromRecords({[id = 1, label = "a"], [id = 2, label = "b"]}),
		{{[id = 2], [id = 20, label = "changed"]}},
		(x, y) => x[id] = y[id]
	))`
	if got, want := evalWithStandardLibrary(t, replace).String(), `{[id = 1, label = "a"], [id = 20, label = "changed"]}`; got != want {
		t.Fatalf("replace with comparer = %s, want %s", got, want)
	}
}


func TestStandardLibraryMatchingRowsUsesNestedRecordEquality(t *testing.T) {
	remove := `Table.ToRecords(Table.RemoveMatchingRows(
		Table.FromRecords({
			[key = [inner = 7], label = "remove"],
			[key = [inner = 8], label = "keep"]
		}),
		{[key = [inner = 7]]},
		{"key"}
	))`
	if got, want := evalWithStandardLibrary(t, remove).String(), `{[key = [inner = 8], label = "keep"]}`; got != want {
		t.Fatalf("nested-record remove = %s, want %s", got, want)
	}

	replace := `Table.ToRecords(Table.ReplaceMatchingRows(
		Table.FromRecords({
			[key = [inner = 7], label = "before"],
			[key = [inner = 8], label = "keep"]
		}),
		{{[key = [inner = 7]], [key = [inner = 9], label = "after"]}},
		{"key"}
	))`
	if got, want := evalWithStandardLibrary(t, replace).String(), `{[key = [inner = 9], label = "after"], [key = [inner = 8], label = "keep"]}`; got != want {
		t.Fatalf("nested-record replace = %s, want %s", got, want)
	}
}


func TestStandardLibraryMatchingRowsWithUnaryKeySelector(t *testing.T) {
	remove := `Table.ToRecords(Table.RemoveMatchingRows(
		Table.FromRecords({[id = 1, label = "a"], [id = 2, label = "b"], [id = 3, label = "c"]}),
		{[id = 2]},
		each [id]
	))`
	if got, want := evalWithStandardLibrary(t, remove).String(), `{[id = 1, label = "a"], [id = 3, label = "c"]}`; got != want {
		t.Fatalf("remove with unary key selector = %s, want %s", got, want)
	}

	replace := `Table.ToRecords(Table.ReplaceMatchingRows(
		Table.FromRecords({[id = 1, label = "a"], [id = 2, label = "b"]}),
		{{[id = 2], [id = 20, label = "changed"]}},
		each [id]
	))`
	if got, want := evalWithStandardLibrary(t, replace).String(), `{[id = 1, label = "a"], [id = 20, label = "changed"]}`; got != want {
		t.Fatalf("replace with unary key selector = %s, want %s", got, want)
	}
}
