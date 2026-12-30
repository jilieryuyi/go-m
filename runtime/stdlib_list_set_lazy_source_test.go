package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListSetFiltersOrdinarySourceExpressionsPreserveConstructionLaziness(t *testing.T) {
	tests := []struct {
		name string
		expr string
		want string
	}{
		{name: "intersect", expr: "List.Intersect({First, Second})", want: "2"},
		{name: "difference", expr: "List.Difference({First, Second})", want: "1"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.expr)
			if len(diagnostics) != 0 {
				t.Fatalf("parse source expression: %v", diagnostics)
			}

			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}

			var firstListCalls, secondListCalls int
			var firstOneCalls, firstTwoCalls, membershipTwoCalls, membershipThreeCalls int
			if err := environment.DefineThunk("First", NewThunk(func(*EvaluationContext) (Value, error) {
				firstListCalls++
				return Value{kind: KindList, lazyList: []*Thunk{
					NewThunk(func(*EvaluationContext) (Value, error) {
						firstOneCalls++
						return NumberFromInt64(1), nil
					}),
					NewThunk(func(*EvaluationContext) (Value, error) {
						firstTwoCalls++
						return NumberFromInt64(2), nil
					}),
				}}, nil
			})); err != nil {
				t.Fatal(err)
			}
			if err := environment.DefineThunk("Second", NewThunk(func(*EvaluationContext) (Value, error) {
				secondListCalls++
				return Value{kind: KindList, lazyList: []*Thunk{
					NewThunk(func(*EvaluationContext) (Value, error) {
						membershipTwoCalls++
						return NumberFromInt64(2), nil
					}),
					NewThunk(func(*EvaluationContext) (Value, error) {
						membershipThreeCalls++
						return NumberFromInt64(3), nil
					}),
				}}, nil
			})); err != nil {
				t.Fatal(err)
			}

			result, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err != nil {
				t.Fatalf("evaluate %s: %v", test.expr, err)
			}
			if result.Kind() != KindList || result.listGenerator == nil {
				t.Fatalf("result = %v; want generated list", result.Kind())
			}
			if firstListCalls+secondListCalls+firstOneCalls+firstTwoCalls+membershipTwoCalls+membershipThreeCalls != 0 {
				t.Fatalf("construction forced input thunks: outer=(%d,%d), first=(%d,%d), membership=(%d,%d)",
					firstListCalls, secondListCalls, firstOneCalls, firstTwoCalls, membershipTwoCalls, membershipThreeCalls)
			}

			context := NewEvaluationContext()
			iterator, err := NewListIterator(result, context)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := iterator.Close(); closeErr != nil {
					t.Errorf("close lazy List-set result iterator: %v", closeErr)
				}
			})
			value, ok, err := iterator.NextWithContext(context)
			if err != nil || !ok || value.String() != test.want {
				t.Fatalf("first result = %v, %v, %v; want %s", value, ok, err, test.want)
			}
			if firstListCalls != 1 || secondListCalls != 1 || membershipTwoCalls != 1 || membershipThreeCalls != 1 {
				t.Fatalf("first demand did not prepare membership inputs exactly once: outer=(%d,%d), membership=(%d,%d)",
					firstListCalls, secondListCalls, membershipTwoCalls, membershipThreeCalls)
			}
		})
	}
}

func TestListSetKnownLiteralShapeValidationDoesNotForceInnerItems(t *testing.T) {
	program, diagnostics := parser.Parse("List.Intersect({{First}, {Second}})")
	if len(diagnostics) != 0 {
		t.Fatalf("parse source expression: %v", diagnostics)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	var firstCalls, secondCalls int
	if err := environment.DefineThunk("First", NewThunk(func(*EvaluationContext) (Value, error) {
		firstCalls++
		return NumberFromInt64(1), nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := environment.DefineThunk("Second", NewThunk(func(*EvaluationContext) (Value, error) {
		secondCalls++
		return NumberFromInt64(2), nil
	})); err != nil {
		t.Fatal(err)
	}

	result, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate literal set-operation arguments: %v", err)
	}
	if result.Kind() != KindList || result.listGenerator == nil {
		t.Fatalf("result = %v; want generated list", result.Kind())
	}
	if firstCalls != 0 || secondCalls != 0 {
		t.Fatalf("literal shape validation forced inner items: First=%d Second=%d", firstCalls, secondCalls)
	}
}
