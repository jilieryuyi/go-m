package runtime

import "testing"

type panicLegacyCallable struct{}

func (panicLegacyCallable) Call([]Value) Value {
	panic("legacy extension panic")
}

func TestLegacyCallableDepthReservationReleasedOnPanic(t *testing.T) {
	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
	func() {
		defer func() {
			if recovered := recover(); recovered != "legacy extension panic" {
				t.Fatalf("panic = %v, want legacy extension panic", recovered)
			}
		}()
		_, _ = invokeLegacyCallableWithContext(panicLegacyCallable{}, nil, ctx)
	}()
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("panic leaked depth frames: %d", depth)
	}
}

func TestLegacyCallableDepthHelperCreatesContextWhenNil(t *testing.T) {
	result, err := invokeLegacyCallableWithContext(&contextCapturingExtension{}, nil, nil)
	if err != nil {
		t.Fatalf("invoke with nil context: %v", err)
	}
	if number, ok := result.Number(); !ok || number.Num().Int64() != 99 {
		t.Fatalf("result = %v, want 99", result)
	}
}
