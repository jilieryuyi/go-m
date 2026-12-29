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


func TestListSetFiltersNestedListsAndRecordsFromMExpressions(t *testing.T) {
	tests := []struct {
		name string
		expr string
		want Value
	}{
		{
			name: "intersect nested lists",
			expr: "List.Intersect({{{1, 2}, {1, 2}}, {{1, 2}}})",
			want: ListValue(ListValue(NumberFromInt64(1), NumberFromInt64(2))),
		},
		{
			name: "difference nested lists",
			expr: "List.Difference({{{1, 2}, {3, 4}}, {{1, 2}}})",
			want: ListValue(ListValue(NumberFromInt64(3), NumberFromInt64(4))),
		},
		{
			name: "intersect nested records",
			expr: "List.Intersect({{[a=1, b={2, 3}], [a=1, b={2, 3}]}, {[a=1, b={2, 3}]}})",
			want: ListValue(mustRecordForListSetTest(t,
				RecordField{Name: "a", Value: NumberFromInt64(1)},
				RecordField{Name: "b", Value: ListValue(NumberFromInt64(2), NumberFromInt64(3))},
			)),
		},
		{
			name: "record equality ignores field order",
			expr: "List.Intersect({{[a=1, b=2]}, {[b=2, a=1]}})",
			want: ListValue(mustRecordForListSetTest(t,
				RecordField{Name: "a", Value: NumberFromInt64(1)},
				RecordField{Name: "b", Value: NumberFromInt64(2)},
			)),
		},
		{
			name: "difference nested records",
			expr: "List.Difference({{[a=1, b={2, 3}], [a=4, b={5}]}, {[a=1, b={2, 3}]}})",
			want: ListValue(mustRecordForListSetTest(t,
				RecordField{Name: "a", Value: NumberFromInt64(4)},
				RecordField{Name: "b", Value: ListValue(NumberFromInt64(5))},
			)),
		},
		{
			name: "intersect mixed scalar and composite values",
			expr: "List.Intersect({{1, [a=2], {3}}, {{3}, [a=2], 1}})",
			want: ListValue(
				NumberFromInt64(1),
				mustRecordForListSetTest(t, RecordField{Name: "a", Value: NumberFromInt64(2)}),
				ListValue(NumberFromInt64(3)),
			),
		},
		{
			name: "intersect three lists",
			expr: "List.Intersect({{1, 2, 3, 4}, {2, 3, 4}, {3, 4, 5}})",
			want: ListValue(NumberFromInt64(3), NumberFromInt64(4)),
		},
		{
			name: "difference excludes values found in any later list",
			expr: "List.Difference({{1, 2, 3, 4, 5}, {2}, {4}})",
			want: ListValue(NumberFromInt64(1), NumberFromInt64(3), NumberFromInt64(5)),
		},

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
			result, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err != nil {
				t.Fatalf("evaluate %q: %v", test.expr, err)
			}
			actual, err := result.ListWithContext(NewEvaluationContext())
			if err != nil {
				t.Fatalf("materialize %q: %v", test.expr, err)
			}
			expected, err := test.want.ListWithContext(NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			if len(actual) != len(expected) {
				t.Fatalf("%s returned %d values, want %d: %v", test.expr, len(actual), len(expected), result)
			}
			for index := range actual {
				equal, compareErr := valuesEqualWithContext(actual[index], expected[index], NewEvaluationContext())
				if compareErr != nil || !equal {
					t.Fatalf("%s item %d = %v, want %v (equal=%t, err=%v)",
						test.expr, index, actual[index], expected[index], equal, compareErr)
				}
			}
		})
	}
}

func mustRecordForListSetTest(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	value, err := RecordValue(fields...)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
