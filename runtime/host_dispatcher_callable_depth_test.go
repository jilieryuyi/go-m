package runtime

import (
	"errors"
	"testing"
)

func TestHostFunctionDispatcherAccountsLegacyExtensionDepth(t *testing.T) {
	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
	extension := &contextCapturingExtension{context: ctx}

	result, err := invokeHostFunction(FunctionValue(extension), nil, ctx)
	if err != nil {
		t.Fatalf("invokeHostFunction: %v", err)
	}
	if number, ok := result.Number(); !ok || number.Num().Int64() != 99 {
		t.Fatalf("result = %v, want 99", result)
	}
	if extension.calls != 1 {
		t.Fatalf("extension Call count = %d, want 1", extension.calls)
	}
	if !errors.Is(extension.nestedErr, ErrEvaluationDepthLimit) {
		t.Fatalf("nested evaluation error = %v, want depth limit", extension.nestedErr)
	}
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("dispatcher leaked depth frames: %d", depth)
	}
}
