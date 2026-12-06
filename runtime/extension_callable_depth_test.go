package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/token"
)

type contextCapturingExtension struct {
	context *EvaluationContext
	calls int
	nestedErr error
}

func (extension *contextCapturingExtension) Call([]Value) Value {
	extension.calls++
	_, extension.nestedErr = NewEvaluator().EvaluateWithContext(
		&ast.Literal{Kind: token.Number, Value: "1"},
		NewEnvironment(nil),
		extension.context,
	)
	return NumberFromInt64(99)
}

func TestLegacyExtensionCallableConsumesSharedDepthBudget(t *testing.T) {
	program, diagnostics := parser.Parse("extension()")
	if len(diagnostics) != 0 {
		t.Fatalf("parse extension call: %v", diagnostics)
	}
	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 2)
	extension := &contextCapturingExtension{context: ctx}
	environment := NewEnvironment(nil)
	if err := environment.Define("extension", FunctionValue(extension)); err != nil {
		t.Fatal(err)
	}

	_, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, ctx)
	if err != nil {
		t.Fatalf("outer extension invocation unexpectedly failed: %v", err)
	}
	if extension.calls != 1 {
		t.Fatalf("extension Call count = %d, want 1", extension.calls)
	}
	if !errors.Is(extension.nestedErr, ErrEvaluationDepthLimit) {
		t.Fatalf("nested evaluation error = %v, want depth limit", extension.nestedErr)
	}
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("extension invocation leaked depth frames: %d", depth)
	}
}
