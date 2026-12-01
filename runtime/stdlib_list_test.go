package runtime

import (
	"errors"
	"math/big"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryListSearchAndSetOperations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Contains({1, 2, 3}, 2)`, "true"},
		{`List.Contains({[a = 1]}, [a = 1])`, "true"},
		{`List.Contains({1, 2, 3}, 9)`, "false"},
		{`List.PositionOf({4, 7, 7, 9}, 7)`, "1"},
		{`List.PositionOf({4, 7, 9}, 8)`, "-1"},
		{`List.Distinct({1, 2, 1, 3, 2})`, "{1, 2, 3}"},
		{`List.Distinct({[a = 1], [a = 1], [a = 2]})`, "{[a = 1], [a = 2]}"},
		{`List.RemoveNulls({null, 1, null, 2})`, "{1, 2}"},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListNumericAggregates(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Sum({1, 2, 3})`, "6"},
		{`List.Sum({1/2, null, 1/4})`, "3/4"},
		{`List.Sum({})`, "0"},
		{`List.Average({1, 2, 3})`, "2"},
		{`List.Average({1/2, null, 1})`, "3/4"},
		{`List.Average({null, null})`, "null"},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListNumericAggregatesRejectNonNumbers(t *testing.T) {
	for _, source := range []string{`List.Sum({1, "x"})`, `List.Average({true})`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected type error", source)
		}
	}
}


func TestStandardLibraryListRangeOperations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.FirstN({1, 2, 3, 4}, 2)`, "{1, 2}"},
		{`List.FirstN({1, 2}, 8)`, "{1, 2}"},
		{`List.LastN({1, 2, 3, 4}, 2)`, "{3, 4}"},
		{`List.LastN({1, 2}, 0)`, "{}"},
		{`List.InsertRange({1, 2, 4}, 2, {3, 3})`, "{1, 2, 3, 3, 4}"},
		{`List.InsertRange({1, 2}, 2, {})`, "{1, 2}"},
		{`List.RemoveRange({1, 2, 3, 4}, 1, 2)`, "{1, 4}"},
		{`List.RemoveRange({1, 2}, 2, 0)`, "{1, 2}"},
		{`List.ReplaceRange({1, 2, 3, 4}, 1, 2, {8, 9, 10})`, "{1, 8, 9, 10, 4}"},
		{`List.ReplaceRange({1, 2}, 2, 0, {3})`, "{1, 2, 3}"},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListRangeOperationsRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.FirstN({1}, -1)`,
		`List.LastN({1}, 1/2)`,
		`List.InsertRange({1}, 2, {3})`,
		`List.RemoveRange({1, 2}, 1, 2)`,
		`List.ReplaceRange({1, 2}, 0, 3, {})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected range/argument error", source)
		}
	}
}

func TestStandardLibraryListSetOperations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Union({{1, 2, 1}, {2, 3}, {3, 4}})`, "{1, 2, 3, 4}"},
		{`List.Intersect({{1, 2, 2, 3}, {2, 3, 4}, {0, 3, 2}})`, "{2, 3}"},
		{`List.Difference({{1, 2, 2, 3, 4}, {2, 4}, {4}})`, "{1, 3}"},
		{`List.Union({{[a = 1]}, {[a = 1], [a = 2]}})`, "{[a = 1], [a = 2]}"},
		{`List.Intersect({{1, 2}, {3, 4}})`, "{}"},
		{`List.Difference({{1, 2}, {1, 2}})`, "{}"},
		{`List.Split({1, 2, 3, 4, 5}, 2)`, "{{1, 2}, {3, 4}, {5}}"},
		{`List.Split({}, 3)`, "{}"},
		{`List.Split({1}, 9223372036854775807)`, "{{1}}"},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListSetAndSplitRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.Union({1, 2})`,
		`List.Intersect({{1}, 2})`,
		`List.Split({1, 2}, 0)`,
		`List.Split({1, 2}, 1/2)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected argument error", source)
		}
	}
}

func TestListCombineAndZipAcceptDynamicOuterAndInnerLists(t *testing.T) {
	dynamic := func(values ...Value) Value {
		generator := &listGeneratorData{}
		generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index >= int64(len(values)) { return Value{}, false, nil }
			return values[index], true, nil
		}
		return Value{kind: KindList, listGenerator: generator}
	}
	tests := []struct {
		name string
		source Value
		expression string
		want string
	}{
		{
			name: "Combine dynamic outer and inner",
			source: dynamic(ListValue(NumberFromInt64(1), NumberFromInt64(2)), dynamic(NumberFromInt64(3), NumberFromInt64(4))),
			expression: `List.Combine(source)`,
			want: "{1, 2, 3, 4}",
		},
		{
			name: "Zip dynamic outer and inner",
			source: dynamic(dynamic(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)), dynamic(NumberFromInt64(4), NumberFromInt64(5))),
			expression: `List.Zip(source)`,
			want: "{{1, 4}, {2, 5}}",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if err := env.Define("source", test.source); err != nil { t.Fatal(err) }
			got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
			if err != nil { t.Fatal(err) }
			if got.String() != test.want { t.Fatalf("result = %s, want %s", got, test.want) }
		})
	}
}


func TestListSearchStopsBeforeForcingTheTail(t *testing.T) {
	for _, test := range []struct {
		name string
		expression string
		want string
	}{
		{name: "Contains", expression: `List.Contains(source, 1)`, want: "true"},
		{name: "PositionOf", expression: `List.PositionOf(source, 1)`, want: "0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index == 0 {
					return NumberFromInt64(1), true, nil
				}
				return Value{}, false, ErrEvaluationRowLimit
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil {
				t.Fatal(err)
			}
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("result = %s, want %s", got.String(), test.want)
			}
			if calls != 1 {
				t.Fatalf("source generator calls = %d, want 1 (search must stop at first match)", calls)
			}
		})
	}
}

func TestListSearchPropagatesDeferredTailErrorsWhenNoMatchExists(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(1), true, nil
		}
		return Value{}, false, ErrEvaluationRowLimit
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", Value{kind: KindList, listGenerator: generator}); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.Contains(source, 9)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("search error = %v, want deferred tail error", err)
	}
}


func TestListNumericAggregatesConsumeGeneratedListsIncrementally(t *testing.T) {
	for _, test := range []struct {
		name string
		expression string
		want string
	}{
		{name: "Sum", expression: `List.Sum(source)`, want: "3/4"},
		{name: "Average", expression: `List.Average(source)`, want: "3/8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := []Value{
				NumberValue(new(big.Rat).SetFrac64(1, 2)),
				NullValue(),
				NumberValue(new(big.Rat).SetFrac64(1, 4)),
			}
			calls := 0
			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index >= int64(len(values)) {
					return Value{}, false, nil
				}
				return values[index], true, nil
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", Value{kind: KindList, listGenerator: generator}); err != nil {
				t.Fatal(err)
			}
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("result = %s, want %s", got.String(), test.want)
			}
			if calls != len(values)+1 {
				t.Fatalf("generator calls = %d, want %d including EOF probe", calls, len(values)+1)
			}
		})
	}
}
