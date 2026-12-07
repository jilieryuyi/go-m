package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListSliceCountOperationsShareBoundarySemantics(t *testing.T) {
	tests := []struct {
		expression string
		want       string
	}{
		{`List.FirstN({1, 2, 3, 4}, 0)`, `{}`},
		{`List.FirstN({1, 2, 3, 4}, 2)`, `{1, 2}`},
		{`List.FirstN({1, 2}, 9)`, `{1, 2}`},
		{`List.Take({1, 2, 3, 4}, 0)`, `{}`},
		{`List.Take({1, 2, 3, 4}, 2)`, `{1, 2}`},
		{`List.Take({1, 2}, 9)`, `{1, 2}`},
		{`List.LastN({1, 2, 3, 4}, 0)`, `{}`},
		{`List.LastN({1, 2, 3, 4}, 2)`, `{3, 4}`},
		{`List.LastN({1, 2}, 9)`, `{1, 2}`},
		{`List.Skip({1, 2, 3, 4}, 0)`, `{1, 2, 3, 4}`},
		{`List.Skip({1, 2, 3, 4}, 2)`, `{3, 4}`},
		{`List.Skip({1, 2}, 9)`, `{}`},
		{`List.RemoveFirstN({1, 2, 3, 4}, 0)`, `{1, 2, 3, 4}`},
		{`List.RemoveFirstN({1, 2, 3, 4}, 2)`, `{3, 4}`},
		{`List.RemoveLastN({1, 2, 3, 4}, 0)`, `{1, 2, 3, 4}`},
		{`List.RemoveLastN({1, 2, 3, 4}, 2)`, `{1, 2}`},
		{`List.Skip({1, 2, 3, 4})`, `{2, 3, 4}`},
		{`List.Skip({1, 2, 3, 4}, null)`, `{2, 3, 4}`},
		{`List.RemoveFirstN({1, 2, 3, 4})`, `{2, 3, 4}`},
		{`List.RemoveFirstN({1, 2, 3, 4}, null)`, `{2, 3, 4}`},
		{`List.RemoveLastN({1, 2, 3, 4})`, `{1, 2, 3}`},
		{`List.RemoveLastN({1, 2, 3, 4}, null)`, `{1, 2, 3}`},
	}
	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.expression).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.expression, got, test.want)
			}
		})
	}
}

func TestListSliceCountOperationsRemainLazyAndRespectDemand(t *testing.T) {
	tests := []struct {
		expression string
		first      string
		maxCalls   int
	}{
		{expression: `List.FirstN(source, 2)`, first: "1", maxCalls: 1},
		{expression: `List.Take(source, 2)`, first: "1", maxCalls: 1},
		{expression: `List.Skip(source, 2)`, first: "3", maxCalls: 3},
		{expression: `List.RemoveFirstN(source, 2)`, first: "3", maxCalls: 3},
		{expression: `List.Range(source, 2, 1)`, first: "3", maxCalls: 3},
		{expression: `List.LastN(source, 2)`, first: "2", maxCalls: 4},
	}
	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			calls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index >= 3 {
					return Value{}, false, nil
				}
				return NumberFromInt64(index + 1), true, nil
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
				t.Fatalf("parse %q: %v", test.expression, diagnostics)
			}
			result, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil {
				t.Fatalf("construct %s: %v", test.expression, err)
			}
			if calls != 0 {
				t.Fatalf("construction forced source %d times", calls)
			}
			first, err := result.ListItem(NewEvaluationContext(), 0)
			if err != nil || first.String() != test.first {
				t.Fatalf("first item = %s, err=%v; want %s", first.String(), err, test.first)
			}
			if calls > test.maxCalls {
				t.Fatalf("source calls = %d, want at most %d after first demand", calls, test.maxCalls)
			}
		})
	}
}

func TestListSliceCountZeroDoesNotDemandDynamicSource(t *testing.T) {
	for _, expression := range []string{
		`List.FirstN(source, 0)`,
		`List.Take(source, 0)`,
		`List.LastN(source, 0)`,
	} {
		t.Run(expression, func(t *testing.T) {
			calls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
				calls++
				return Value{}, false, nil
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil {
				t.Fatal(err)
			}
			program, diagnostics := parser.Parse(expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			result, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil {
				t.Fatal(err)
			}
			if calls != 0 {
				t.Fatalf("zero-count construction forced source %d times", calls)
			}
			if got := result.String(); got != "{}" {
				t.Fatalf("zero-count result = %s, want {}", got)
			}
			if calls != 0 {
				t.Fatalf("zero-count result inspection forced source %d times", calls)
			}
		})
	}
}

func TestListSliceCountValidationPrecedesDynamicSourceDemand(t *testing.T) {
	for _, expression := range []string{
		`List.FirstN(source, -1)`,
		`List.Take(source, 1/2)`,
		`List.LastN(source, "2")`,
		`List.Skip(source, -1)`,
		`List.RemoveFirstN(source, 1/2)`,
		`List.RemoveLastN(source, -1)`,
	} {
		t.Run(expression, func(t *testing.T) {
			calls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
				calls++
				return NumberFromInt64(1), true, nil
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil {
				t.Fatal(err)
			}
			program, diagnostics := parser.Parse(expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse %q: %v", expression, diagnostics)
			}
			_, err := NewEvaluator().Evaluate(program.Expression, env)
			if err == nil {
				t.Fatal("expected invalid count error")
			}
			if errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("unexpected source-demand error: %v", err)
			}
			if calls != 0 {
				t.Fatalf("invalid count forced source %d times", calls)
			}
		})
	}
}
