package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestTableEquationCriteriaKeySelectorsAndComparers(t *testing.T) {
	tests := []struct {
		name string
		source string
		want string
	}{
		{
			name: "contains unary key selector",
			source: `Table.Contains(Table.FromRecords({[A=1, B=2], [A=2, B=3]}), [A=1], each [A])`,
			want: "true",
		},
		{
			name: "contains binary comparer",
			source: `Table.Contains(Table.FromRecords({[A=1, B=2], [A=2, B=3]}), [A=1], (row, key) => row[A] = key[A])`,
			want: "true",
		},
		{
			name: "contains nested record key selector",
			source: `Table.Contains(Table.FromRecords({[A=[X=1], B=2]}), [A=[X=1]], each [A])`,
			want: "true",
		},
		{
			name: "contains null key selector",
			source: `Table.Contains(Table.FromRecords({[A=null]}), [A=null], each [A])`,
			want: "true",
		},
		{
			name: "contains exact rational key selector",
			source: `Table.Contains(Table.FromRecords({[A=1.0]}), [A=1], each [A])`,
			want: "true",
		},
		{
			name: "contains any unary key selector",
			source: `Table.ContainsAny(Table.FromRecords({[A=1], [A=2]}), {[A=3], [A=2]}, each [A])`,
			want: "true",
		},
		{
			name: "contains all unary key selector",
			source: `Table.ContainsAll(Table.FromRecords({[A=1], [A=2]}), {[A=1], [A=2]}, each [A])`,
			want: "true",
		},
		{
			name: "remove matching rows unary key selector",
			source: `Table.RowCount(Table.RemoveMatchingRows(Table.FromRecords({[A=1, B=2], [A=2, B=3]}), {[A=1]}, each [A]))`,
			want: "1",
		},
		{
			name: "remove matching rows binary comparer",
			source: `Table.RowCount(Table.RemoveMatchingRows(Table.FromRecords({[A=1, B=2], [A=2, B=3]}), {[A=1]}, (row, key) => row[A] = key[A]))`,
			want: "1",
		},
		{
			name: "replace matching rows unary key selector",
			source: `List.First(Table.ToRecords(Table.ReplaceMatchingRows(Table.FromRecords({[A=1, B=2], [A=2, B=3]}), {{[A=1], [A=1, B=9]}}, each [A])))[B]`,
			want: "9",
		},
		{
			name: "replace matching rows binary comparer",
			source: `List.First(Table.ToRecords(Table.ReplaceMatchingRows(Table.FromRecords({[A=1, B=2], [A=2, B=3]}), {{[A=1], [A=1, B=9]}}, (row, key) => row[A] = key[A])))[B]`,
			want: "9",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestTableEquationCriteriaRejectsUnsupportedFunctionArity(t *testing.T) {
	for _, source := range []string{
		`Table.Contains(Table.FromRecords({[A=1]}), [A=1], () => true)`,
		`Table.Contains(Table.FromRecords({[A=1]}), [A=1], (a, b, c) => true)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		_, err := NewEvaluator().Evaluate(program.Expression, environment)
		if err == nil || !strings.Contains(err.Error(), "equationCriteria function must accept") {
			t.Errorf("%s: error = %v, want explicit unsupported-arity error", source, err)
		}
	}
}


func TestTableEquationCriteriaPropagatesSelectorErrors(t *testing.T) {
	source := `Table.Contains(Table.FromRecords({[A=1]}), [A=1], each error "selector failed")`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil || !strings.Contains(err.Error(), "selector failed") {
		t.Fatalf("evaluation error = %v, want selector failure to propagate", err)
	}
}

func TestTableEquationCriteriaValidatesColumnLists(t *testing.T) {
	for _, source := range []string{
		`Table.Contains(Table.FromRecords({[A=1]}), [A=1], {"Missing"})`,
		`Table.Contains(Table.FromRecords({[A=1]}), [A=1], {"A", "A"})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected criteria validation error", source)
		}
	}
}
