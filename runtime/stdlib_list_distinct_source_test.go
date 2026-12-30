package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// TestListDistinctSourceExpressionPreservesDemand verifies the public M call
// path, rather than only the internal helper: evaluating List.Distinct must
// not force source elements, and consuming its output must advance lazily.
func TestListDistinctSourceExpressionPreservesDemand(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Distinct({Gate, Gate, Next})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse source expression: %v", diagnostics)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}

	gateCalls := 0
	nextCalls := 0
	if err := environment.DefineThunk("Gate", NewThunk(func(*EvaluationContext) (Value, error) {
		gateCalls++
		return NumberFromInt64(1), nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := environment.DefineThunk("Next", NewThunk(func(*EvaluationContext) (Value, error) {
		nextCalls++
		return NumberFromInt64(2), nil
	})); err != nil {
		t.Fatal(err)
	}

	result, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate List.Distinct: %v", err)
	}
	if result.Kind() != KindList {
		t.Fatalf("result kind = %v, want list", result.Kind())
	}
	if gateCalls != 0 || nextCalls != 0 {
		t.Fatalf("construction forced source values: Gate=%d Next=%d", gateCalls, nextCalls)
	}

	context := NewEvaluationContext()
	iterator, err := NewListIterator(result, context)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close List.Distinct result iterator: %v", closeErr)
		}
	})

	first, ok, err := iterator.NextWithContext(context)
	if err != nil || !ok || first.String() != "1" {
		t.Fatalf("first distinct item = %v, %v, %v; want 1", first, ok, err)
	}
	if gateCalls != 1 || nextCalls != 0 {
		t.Fatalf("first demand evaluated Gate=%d Next=%d; want 1 and 0", gateCalls, nextCalls)
	}

	second, ok, err := iterator.NextWithContext(context)
	if err != nil || !ok || second.String() != "2" {
		t.Fatalf("second distinct item = %v, %v, %v; want 2", second, ok, err)
	}
	if gateCalls != 1 || nextCalls != 1 {
		t.Fatalf("second demand evaluated Gate=%d Next=%d; want 1 and 1", gateCalls, nextCalls)
	}

	_, ok, err = iterator.NextWithContext(context)
	if err != nil || ok {
		t.Fatalf("terminal read = ok %v, err %v; want clean EOF", ok, err)
	}
	if gateCalls != 1 || nextCalls != 1 {
		t.Fatalf("EOF re-evaluated source values: Gate=%d Next=%d", gateCalls, nextCalls)
	}
}
