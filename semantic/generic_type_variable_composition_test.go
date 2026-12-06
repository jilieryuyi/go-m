package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func inferSourceForGenericComposition(t *testing.T, source string) (*TypeInference, astExpr) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", diagnostics)
	}
	inference := InferTypes(program, nil)
	if len(inference.Diagnostics) != 0 {
		t.Fatalf("inference diagnostics: %+v", inference.Diagnostics)
	}
	return inference, program.Expression
}

type astExpr = interface{}

// TestSourceGenericTypeVariableFlowsThroughListShape verifies that explicit
// type variables participate in structural unification, not only scalar
// parameter matching.
func TestSourceGenericTypeVariableFlowsThroughListShape(t *testing.T) {
	program, diagnostics := parser.Parse(`let first = (values as {typevar T}) as typevar T => values{0} in first({42})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", diagnostics)
	}
	inference := InferTypes(program, nil)
	if len(inference.Diagnostics) != 0 {
		t.Fatalf("inference diagnostics: %+v", inference.Diagnostics)
	}
	got, ok := inference.TypeFor(program.Expression)
	if !ok || got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("invocation type = %v, want number", got)
	}
}

// TestSourceGenericTypeVariableSharesEvidenceAcrossNestedAndScalarArguments
// verifies that one variable is unified consistently across different
// structural positions in a single invocation.
func TestSourceGenericTypeVariableSharesEvidenceAcrossNestedAndScalarArguments(t *testing.T) {
	program, diagnostics := parser.Parse(`let combine = (values as {typevar T}, fallback as typevar T) as typevar T => fallback in combine({1}, 2)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", diagnostics)
	}
	inference := InferTypes(program, nil)
	if len(inference.Diagnostics) != 0 {
		t.Fatalf("inference diagnostics: %+v", inference.Diagnostics)
	}
	got, ok := inference.TypeFor(program.Expression)
	if !ok || got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("invocation type = %v, want number", got)
	}
}

// TestSourceGenericTypeVariableRejectsNestedScalarConflict verifies that
// conflicting evidence is reported even when the first occurrence is nested
// inside a list type.
func TestSourceGenericTypeVariableRejectsNestedScalarConflict(t *testing.T) {
	program, diagnostics := parser.Parse(`let combine = (values as {typevar T}, fallback as typevar T) as typevar T => fallback in combine({1}, "text")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", diagnostics)
	}
	inference := InferTypes(program, nil)
	if len(inference.Diagnostics) == 0 {
		t.Fatal("expected conflicting generic evidence diagnostic")
	}
}
