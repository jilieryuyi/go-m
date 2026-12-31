package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestSourceGenericFunctionInfersReturnType(t *testing.T) {
	program, diagnostics := parser.Parse(`let identity = (value as typevar T) as typevar T => value in identity(42)`)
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

func TestSourceGenericFunctionRejectsConflictingArguments(t *testing.T) {
	program, diagnostics := parser.Parse(`let merge = (left as typevar T, right as typevar T) as typevar T => left in merge(1, "text")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", diagnostics)
	}
	inference := InferTypes(program, nil)
	if len(inference.Diagnostics) == 0 {
		t.Fatal("expected conflicting generic evidence diagnostic")
	}
}
