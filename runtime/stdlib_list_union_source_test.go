package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// TestListUnionOrdinarySourceExpressionPreservesDemand covers the ordinary
// lazy-list path through parser, evaluator, native dispatch, and iteration.
// Neither the outer list thunks nor inner item thunks should be forced until
// the corresponding output is requested.
func TestListUnionOrdinarySourceExpressionPreservesDemand(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Union({First, Second})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse source expression: %v", diagnostics)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}

	var firstListCalls, secondListCalls int
	var firstItemCalls, duplicateItemCalls, secondItemCalls int
	firstList := NewThunk(func(*EvaluationContext) (Value, error) {
		firstListCalls++
		return Value{kind: KindList, lazyList: []*Thunk{
			NewThunk(func(*EvaluationContext) (Value, error) {
				firstItemCalls++
				return NumberFromInt64(1), nil
			}),
			NewThunk(func(*EvaluationContext) (Value, error) {
				duplicateItemCalls++
				return NumberFromInt64(2), nil
			}),
		}}, nil
	})
	secondList := NewThunk(func(*EvaluationContext) (Value, error) {
		secondListCalls++
		return Value{kind: KindList, lazyList: []*Thunk{
			NewThunk(func(*EvaluationContext) (Value, error) {
				secondItemCalls++
				return NumberFromInt64(2), nil
			}),
			NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(3), nil
			}),
		}}, nil
	})
	if err := environment.DefineThunk("First", firstList); err != nil {
		t.Fatal(err)
	}
	if err := environment.DefineThunk("Second", secondList); err != nil {
		t.Fatal(err)
	}

	result, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate List.Union: %v", err)
	}
	if result.Kind() != KindList || result.listGenerator == nil {
		t.Fatalf("List.Union result = %v; want generated list", result.Kind())
	}
	if firstListCalls+secondListCalls+firstItemCalls+duplicateItemCalls+secondItemCalls != 0 {
		t.Fatalf("construction forced source values: outer=(%d,%d), inner=(%d,%d,%d)",
			firstListCalls, secondListCalls, firstItemCalls, duplicateItemCalls, secondItemCalls)
	}

	context := NewEvaluationContext()
	iterator, err := NewListIterator(result, context)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close List.Union result iterator: %v", closeErr)
		}
	})

	first, ok, err := iterator.NextWithContext(context)
	if err != nil || !ok || first.String() != "1" {
		t.Fatalf("first union item = %v, %v, %v; want 1", first, ok, err)
	}
	if firstListCalls != 1 || secondListCalls != 0 || firstItemCalls != 1 ||
		duplicateItemCalls != 0 || secondItemCalls != 0 {
		t.Fatalf("first demand forced unexpected values: outer=(%d,%d), inner=(%d,%d,%d)",
			firstListCalls, secondListCalls, firstItemCalls, duplicateItemCalls, secondItemCalls)
	}

	second, ok, err := iterator.NextWithContext(context)
	if err != nil || !ok || second.String() != "2" {
		t.Fatalf("second union item = %v, %v, %v; want 2", second, ok, err)
	}
	if firstListCalls != 1 || secondListCalls != 0 || firstItemCalls != 1 ||
		duplicateItemCalls != 1 || secondItemCalls != 0 {
		t.Fatalf("second demand forced unexpected values: outer=(%d,%d), inner=(%d,%d,%d)",
			firstListCalls, secondListCalls, firstItemCalls, duplicateItemCalls, secondItemCalls)
	}

	third, ok, err := iterator.NextWithContext(context)
	if err != nil || !ok || third.String() != "3" {
		t.Fatalf("third union item = %v, %v, %v; want 3", third, ok, err)
	}
	if firstListCalls != 1 || secondListCalls != 1 || secondItemCalls != 1 {
		t.Fatalf("third demand did not advance to second input as expected: outer=(%d,%d), second item=%d",
			firstListCalls, secondListCalls, secondItemCalls)
	}

	if _, ok, err := iterator.NextWithContext(context); err != nil || ok {
		t.Fatalf("terminal read = ok %v, err %v; want clean EOF", ok, err)
	}
	if firstListCalls != 1 || secondListCalls != 1 {
		t.Fatalf("EOF re-evaluated outer lists: (%d,%d)", firstListCalls, secondListCalls)
	}
}
