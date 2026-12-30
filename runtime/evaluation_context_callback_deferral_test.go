package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestNativeInvocationKeepsOrdinaryPostCallbackCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	function := &NativeFunction{
		Name: "CancelAndReturn",
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			cancel()
			return NumberFromInt64(7), nil
		},
	}
	_, err := function.Invoke(nil, NewEvaluationContextWithContext(host))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ordinary native invocation error = %v, want context.Canceled", err)
	}
}

func TestNativeInvocationReturnsSuccessfulValueInsideScopedDeferral(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	evaluation := NewEvaluationContextWithContext(host)
	function := &NativeFunction{
		Name: "CancelAndReturn",
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			cancel()
			return NumberFromInt64(7), nil
		},
	}

	restore := evaluation.deferPostCancellationForCallback()
	got, err := function.Invoke(nil, evaluation)
	restore()
	if err != nil || got.String() != "7" {
		t.Fatalf("deferred native invocation = %v, %v; want 7", got, err)
	}
	if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
		t.Fatalf("completion after restoring deferral = %v, want context.Canceled", err)
	}
}

func TestClosureInvocationPreservesScopedCancellationBoundary(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		name := "ordinary"
		if deferred {
			name = "scoped"
		}
		t.Run(name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			closure, err := NewClosure(&ast.FunctionExpr{Body: identifier("body")}, NewEnvironment(nil),
				ExpressionEvaluatorFunc(func(ast.Expr, *Environment) (Value, error) {
					cancel()
					return NumberFromInt64(19), nil
				}))
			if err != nil {
				t.Fatal(err)
			}
			evaluation := NewEvaluationContextWithContext(host)
			var restore func()
			if deferred {
				restore = evaluation.deferPostCancellationForCallback()
			}
			got, invokeErr := closure.InvokeWithContext(nil, evaluation)
			if restore != nil {
				restore()
			}
			if deferred {
				if invokeErr != nil || got.String() != "19" {
					t.Fatalf("scoped closure invocation = %v, %v; want 19", got, invokeErr)
				}
				if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
					t.Fatalf("completion after restoring deferral = %v, want context.Canceled", err)
				}
			} else if !errors.Is(invokeErr, context.Canceled) {
				t.Fatalf("ordinary closure invocation error = %v, want context.Canceled", invokeErr)
			}
		})
	}
}

func TestPostCancellationDeferralAlwaysRestoresAfterCallbackExit(t *testing.T) {
	sentinel := errors.New("callback failed")
	for _, test := range []struct {
		name string
		run  func() error
		want error
	}{
		{name: "success", run: func() error { return nil }},
		{name: "error", run: func() error { return sentinel }, want: sentinel},
		{name: "panic", run: func() error { panic("callback panic") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			evaluation := NewEvaluationContextWithContext(host)
			var callbackErr error
			panicked := false
			func() {
				restore := evaluation.deferPostCancellationForCallback()
				defer restore()
				defer func() {
					if recover() != nil {
						panicked = true
					}
				}()
				callbackErr = test.run()
			}()
			if test.name == "panic" && !panicked {
				t.Fatal("callback panic was not observed")
			}
			if test.want != nil && !errors.Is(callbackErr, test.want) {
				t.Fatalf("callback error = %v, want %v", callbackErr, test.want)
			}
			evaluation.mu.Lock()
			remaining := evaluation.postCancellationDeferrals
			evaluation.mu.Unlock()
			if remaining != 0 {
				t.Fatalf("post-cancellation deferrals = %d, want 0", remaining)
			}
			cancel()
			if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
				t.Fatalf("completion check after callback exit = %v, want context.Canceled", err)
			}
		})
	}
}

func TestPostCancellationDeferralRestoreIsIdempotent(t *testing.T) {
	evaluation := NewEvaluationContext()
	restore := evaluation.deferPostCancellationForCallback()
	restore()
	restore()
	evaluation.mu.Lock()
	remaining := evaluation.postCancellationDeferrals
	evaluation.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("post-cancellation deferrals = %d, want 0 after repeated restore", remaining)
	}
}

func TestTypedNativeAndClosureResultsCanBeCommittedBeforeCancellation(t *testing.T) {
	t.Run("typed native", func(t *testing.T) {
		host, cancel := context.WithCancel(context.Background())
		defer cancel()
		evaluation := NewEvaluationContextWithContext(host)
		function := &NativeFunction{
			Name:       "TypedCancelAndReturn",
			ReturnType: &semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
			Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
				cancel()
				return NumberFromInt64(23), nil
			},
		}
		restore := evaluation.deferPostCancellationForCallback()
		got, err := function.Invoke(nil, evaluation)
		restore()
		if err != nil || got.String() != "23" {
			t.Fatalf("typed native result = %v, %v; want 23", got, err)
		}
		if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
			t.Fatalf("typed native completion = %v, want context.Canceled", err)
		}
	})

	t.Run("typed closure", func(t *testing.T) {
		host, cancel := context.WithCancel(context.Background())
		defer cancel()
		evaluation := NewEvaluationContextWithContext(host)
		function := &ast.FunctionExpr{
			Body:       identifier("body"),
			ReturnType: &ast.PrimitiveType{Name: "number"},
		}
		closure, err := NewClosure(function, NewEnvironment(nil),
			ExpressionEvaluatorFunc(func(ast.Expr, *Environment) (Value, error) {
				cancel()
				return NumberFromInt64(29), nil
			}))
		if err != nil {
			t.Fatal(err)
		}
		restore := evaluation.deferPostCancellationForCallback()
		got, err := closure.InvokeWithContext(nil, evaluation)
		restore()
		if err != nil || got.String() != "29" {
			t.Fatalf("typed closure result = %v, %v; want 29", got, err)
		}
		if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
			t.Fatalf("typed closure completion = %v, want context.Canceled", err)
		}
	})
}

func TestScopedDeferralDoesNotBypassPreInvocationCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	cancel()
	evaluation := NewEvaluationContextWithContext(host)
	called := false
	function := &NativeFunction{
		Name: "MustNotRun",
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			called = true
			return NumberFromInt64(1), nil
		},
	}
	if hostErr := evaluation.HostContext().Err(); !errors.Is(hostErr, context.Canceled) {
		t.Fatalf("evaluation host context error before deferral = %v, want context.Canceled", hostErr)
	}
	if entryErr := checkInvocationContext(evaluation); !errors.Is(entryErr, context.Canceled) {
		t.Fatalf("direct invocation-entry check = %v, want context.Canceled", entryErr)
	}
	restore := evaluation.deferPostCancellationForCallback()
	defer restore()
	if evaluation.postCancellationDeferred() {
		t.Fatal("pre-canceled context unexpectedly acquired a callback-completion deferral")
	}
	if _, err := function.Invoke(nil, evaluation); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled invocation error = %v, want context.Canceled (callback called=%t, host context error=%v, deferral active=%t, direct entry check=%v)",
			err, called, evaluation.HostContext().Err(), evaluation.postCancellationDeferred(), checkInvocationContext(evaluation))
	}
	if called {
		t.Fatal("callback ran despite pre-invocation cancellation")
	}
}

func TestScopedDeferralDoesNotMaskTypedCallbackValidationErrors(t *testing.T) {
	t.Run("native return type", func(t *testing.T) {
		host, cancel := context.WithCancel(context.Background())
		defer cancel()
		evaluation := NewEvaluationContextWithContext(host)
		function := &NativeFunction{
			Name:       "WrongTypedCancelAndReturn",
			ReturnType: &semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
			Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
				cancel()
				return TextValue("wrong"), nil
			},
		}
		restore := evaluation.deferPostCancellationForCallback()
		_, err := function.Invoke(nil, evaluation)
		restore()
		if !errors.Is(err, ErrNativeReturnType) {
			t.Fatalf("typed native validation error = %v, want ErrNativeReturnType", err)
		}
	})

	t.Run("closure return type", func(t *testing.T) {
		host, cancel := context.WithCancel(context.Background())
		defer cancel()
		evaluation := NewEvaluationContextWithContext(host)
		closure, err := NewClosure(&ast.FunctionExpr{
			Body:       identifier("body"),
			ReturnType: &ast.PrimitiveType{Name: "number"},
		}, NewEnvironment(nil), ExpressionEvaluatorFunc(func(ast.Expr, *Environment) (Value, error) {
			cancel()
			return TextValue("wrong"), nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		restore := evaluation.deferPostCancellationForCallback()
		_, err = closure.InvokeWithContext(nil, evaluation)
		restore()
		if !errors.Is(err, ErrFunctionTypeMismatch) {
			t.Fatalf("typed closure validation error = %v, want ErrFunctionTypeMismatch", err)
		}
	})
}

func TestNestedPostCancellationDeferralsRestoreIndependently(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	evaluation := NewEvaluationContextWithContext(host)

	outerRestore := evaluation.deferPostCancellationForCallback()
	innerRestore := evaluation.deferPostCancellationForCallback()
	cancel()

	innerRestore()
	if err := checkInvocationCompletionContext(evaluation); err != nil {
		t.Fatalf("completion while outer deferral remains active = %v, want nil", err)
	}

	outerRestore()
	if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
		t.Fatalf("completion after outer restore = %v, want context.Canceled", err)
	}

	// Restoring either scope more than once must not underflow the shared count.
	innerRestore()
	outerRestore()
	evaluation.mu.Lock()
	remaining := evaluation.postCancellationDeferrals
	evaluation.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("post-cancellation deferrals = %d, want 0", remaining)
	}
}

func TestScopedDeferralPreservesCallbackErrorAfterCancellation(t *testing.T) {
	sentinel := errors.New("native callback failed")
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	evaluation := NewEvaluationContextWithContext(host)
	function := &NativeFunction{
		Name: "CancelAndFail",
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			cancel()
			return Value{}, sentinel
		},
	}

	restore := evaluation.deferPostCancellationForCallback()
	_, err := function.Invoke(nil, evaluation)
	restore()
	if !errors.Is(err, sentinel) {
		t.Fatalf("scoped invocation error = %v, want callback error %v", err, sentinel)
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("callback error was replaced or joined with cancellation: %v", err)
	}
	if got := checkInvocationCompletionContext(evaluation); !errors.Is(got, context.Canceled) {
		t.Fatalf("completion after callback error = %v, want context.Canceled", got)
	}
}

func TestConcurrentPostCancellationDeferralRestoreIsSafe(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	evaluation := NewEvaluationContextWithContext(host)

	const scopes = 32
	const restorersPerScope = 8
	restores := make([]func(), scopes)
	for i := range restores {
		restores[i] = evaluation.deferPostCancellationForCallback()
	}
	cancel()

	var workers sync.WaitGroup
	for _, restore := range restores {
		restore := restore
		for n := 0; n < restorersPerScope; n++ {
			workers.Add(1)
			go func() {
				defer workers.Done()
				restore()
			}()
		}
	}
	workers.Wait()

	evaluation.mu.Lock()
	remaining := evaluation.postCancellationDeferrals
	evaluation.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("post-cancellation deferrals = %d, want 0 after concurrent restores", remaining)
	}
	if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
		t.Fatalf("completion after concurrent restores = %v, want context.Canceled", err)
	}
}

func TestEnclosingThunkPublishesCallbackCommitBeforeCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	evaluation := NewEvaluationContextWithContext(host)
	calls := 0
	thunk := NewThunk(func(context *EvaluationContext) (Value, error) {
		calls++
		restore := context.deferPostCancellationForCallback()
		cancel()
		value := NumberFromInt64(41)
		restore()
		return value, nil
	})

	got, err := thunk.Force(evaluation)
	if err != nil || got.String() != "41" {
		t.Fatalf("enclosing thunk result = %v, %v; want 41", got, err)
	}
	if calls != 1 || thunk.Status() != ThunkCompleted {
		t.Fatalf("callback owner thunk calls/status = %d/%v, want 1/completed", calls, thunk.Status())
	}
	if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
		t.Fatalf("consumer completion after owner commit = %v, want context.Canceled", err)
	}
}

func TestThunkStartedInsideCallbackDeferralDoesNotInheritPublicationPermit(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	evaluation := NewEvaluationContextWithContext(host)
	var inner *Thunk
	outer := NewThunk(func(context *EvaluationContext) (Value, error) {
		restore := context.deferPostCancellationForCallback()
		defer restore()
		inner = NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(43), nil
		})
		cancel()
		return inner.Force(context)
	})

	if _, err := outer.Force(evaluation); !errors.Is(err, context.Canceled) {
		t.Fatalf("nested thunk force error = %v, want context.Canceled", err)
	}
	if inner == nil || inner.Status() != ThunkPending {
		t.Fatalf("nested lazy thunk status = %v, want pending", inner.Status())
	}
}

func TestPostCancellationDeferralAllowsResourceAdmissionForCompletion(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	evaluation := NewEvaluationContextWithExecutionLimitsAndWork(host, 4, 128, 8, 4)
	restore := evaluation.deferPostCancellationForCallback()
	cancel()

	// Typed callback return validation may need scratch bytes, rows, and work
	// after the callback cancels the host context. Those charges must still use
	// the original shared budgets, rather than failing as cancellation errors.
	for _, reservation := range []struct {
		name string
		run  func() error
	}{
		{name: "combined resources", run: func() error { return evaluation.consumeResources(1, 16) }},
		{name: "work and bytes", run: func() error { return evaluation.consumeWorkAndBytes(1, 16) }},
		{name: "bytes", run: func() error { return evaluation.consumeBytes(16) }},
		{name: "rows", run: func() error { return evaluation.consumeRows(1) }},
	} {
		if err := reservation.run(); err != nil {
			restore()
			t.Fatalf("%s admission during completion = %v, want success", reservation.name, err)
		}
	}
	if got := evaluation.RowsConsumed(); got != 2 {
		restore()
		t.Fatalf("rows consumed during completion = %d, want 2", got)
	}
	if got := evaluation.BytesConsumed(); got != 48 {
		restore()
		t.Fatalf("bytes consumed during completion = %d, want 48", got)
	}
	if got := evaluation.WorkConsumed(); got != 1 {
		restore()
		t.Fatalf("work consumed during completion = %d, want 1", got)
	}

	restore()
	if err := evaluation.consumeResources(1, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("resource admission after completion = %v, want context.Canceled", err)
	}
	if err := evaluation.consumeWorkAndBytes(1, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("work admission after completion = %v, want context.Canceled", err)
	}
	if err := evaluation.consumeBytes(1); !errors.Is(err, context.Canceled) {
		t.Fatalf("byte admission after completion = %v, want context.Canceled", err)
	}
	if err := evaluation.consumeRows(1); !errors.Is(err, context.Canceled) {
		t.Fatalf("row admission after completion = %v, want context.Canceled", err)
	}
}
