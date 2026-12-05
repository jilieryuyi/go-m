package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListSetFilterEmptyAndSingletonOuterInputs(t *testing.T) {
	tests := []struct {
		name string
		expr string
		want string
	}{
		{name: "empty intersect", expr: "List.Intersect({})", want: "{}"},
		{name: "empty difference", expr: "List.Difference({})", want: "{}"},
		{name: "singleton intersect", expr: "List.Intersect({{3, 1, 3, 2, 1}})", want: "{3, 1, 2}"},
		{name: "singleton difference", expr: "List.Difference({{3, 1, 3, 2, 1}})", want: "{3, 1, 2}"},
		{name: "empty first intersect", expr: "List.Intersect({{}, {1, 2}})", want: "{}"},
		{name: "empty first difference", expr: "List.Difference({{}, {1, 2}})", want: "{}"},
		{name: "empty membership intersect", expr: "List.Intersect({{1, 2}, {}})", want: "{}"},
		{name: "empty membership difference", expr: "List.Difference({{1, 2}, {}})", want: "{1, 2}"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.expr)
			if len(diagnostics) != 0 {
				t.Fatalf("parse %q: %v", test.expr, diagnostics)
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			value, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err != nil {
				t.Fatalf("evaluate %q: %v", test.expr, err)
			}
			items, err := value.ListWithContext(NewEvaluationContext())
			if err != nil {
				t.Fatalf("materialize %q: %v", test.expr, err)
			}
			if got := ListValue(items...).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.expr, got, test.want)
			}
		})
	}
}
