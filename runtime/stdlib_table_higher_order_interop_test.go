package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// Table.FromList is an eager table boundary: it must consume the complete
// dynamic list exactly once and preserve the source order produced by nested
// higher-order list adapters.
func TestTableFromListConsumesTransformManyOutputInOrder(t *testing.T) {
	cases := []struct {
		name string
		expression string
		want string
	}{
		{
			name: "row count",
			expression: `Table.RowCount(Table.FromList(List.TransformMany({1, 2}, each {_, _ + 10}, (x, y) => x + y)))`,
			want: "4",
		},
		{
			name: "rows",
			expression: `Table.ToRows(Table.FromList(List.TransformMany({1, 2}, each {_, _ + 10}, (x, y) => x + y)))`,
			want: `{{2}, {12}, {4}, {14}}`,
		},
		{
			name: "columns",
			expression: `Table.ColumnNames(Table.FromList(List.TransformMany({1, 2}, each {_, _ + 10}, (x, y) => x + y)))`,
			want: `{"Column1"}`,
		},
		{
			name: "empty dynamic list",
			expression: `Table.RowCount(Table.FromList(List.Generate(() => 1, each false, each _ + 1)))`,
			want: "0",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse %q: %v", test.expression, diagnostics)
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			value, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err != nil {
				t.Fatalf("%s: %v", test.expression, err)
			}
			if got := value.String(); got != test.want {
				t.Errorf("%s = %s, want %s", test.expression, got, test.want)
			}
		})
	}
}
