package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestInvocationContextDefersCancellationOnlyWithinCallbackCompletion(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	evaluationContext := NewEvaluationContextWithContext(host)

	restore := evaluationContext.deferPostCancellationForCallback()
	cancel()
	if err := checkInvocationContext(evaluationContext); err != nil {
		t.Fatalf("nested callback invocation rejected during completion scope: %v", err)
	}
	leaveDepth, err := evaluationContext.enterEvaluationDepth()
	if err != nil {
		t.Fatalf("nested evaluation depth rejected during completion scope: %v", err)
	}
	leaveDepth()
	restore()

	if err := checkInvocationContext(evaluationContext); !errors.Is(err, context.Canceled) {
		t.Fatalf("invocation context after completion scope = %v, want context.Canceled", err)
	}
}

func TestInvocationContextDoesNotCreateDeferralAfterPreCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	cancel()
	evaluationContext := NewEvaluationContextWithContext(host)

	restore := evaluationContext.deferPostCancellationForCallback()
	defer restore()
	if err := checkInvocationContext(evaluationContext); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled invocation context error = %v, want context.Canceled", err)
	}
}

func TestValidatedArgumentThunkValidatesOnDemandAndMemoizes(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	sourceCalls := 0
	validatorCalls := 0
	rejectionCalls := 0
	source := NewThunk(func(*EvaluationContext) (Value, error) {
		sourceCalls++
		return NumberFromInt64(12), nil
	})
	checked := validatedArgumentThunk(source, &numberType, func(value Value) error {
		validatorCalls++
		if value.Kind() != KindNumber {
			return ErrTypeMismatch
		}
		return nil
	}, func(_ Value, _ error) error {
		rejectionCalls++
		return ErrTypeMismatch
	})

	if sourceCalls != 0 || validatorCalls != 0 {
		t.Fatal("argument was evaluated before the validated thunk was forced")
	}
	context := NewEvaluationContext()
	for i := 0; i < 2; i++ {
		value, err := checked.Force(context)
		if err != nil || value.String() != "12" {
			t.Fatalf("force %d = %v, %v", i, value, err)
		}
	}
	if sourceCalls != 1 || validatorCalls != 1 {
		t.Fatalf("source/validator calls = %d/%d, want 1/1", sourceCalls, validatorCalls)
	}
	if rejectionCalls != 0 {
		t.Fatalf("rejection handler called %d times, want 0", rejectionCalls)
	}
}

func TestValidatedArgumentThunkPreservesSourceError(t *testing.T) {
	sentinel := errors.New("argument evaluation failed")
	validatorCalls := 0
	rejectionCalls := 0
	source := NewThunk(func(*EvaluationContext) (Value, error) {
		return Value{}, sentinel
	})
	checked := validatedArgumentThunk(source, nil, func(Value) error {
		validatorCalls++
		return nil
	}, func(Value, error) error {
		rejectionCalls++
		return ErrTypeMismatch
	})
	_, err := checked.Force(NewEvaluationContext())
	if !errors.Is(err, sentinel) {
		t.Fatalf("force error = %v, want source error", err)
	}
	if validatorCalls != 0 || rejectionCalls != 0 {
		t.Fatalf("validator/rejection calls = %d/%d, want 0/0", validatorCalls, rejectionCalls)
	}
}

func TestOmittedOptionalArgumentThunkReturnsNull(t *testing.T) {
	value, err := omittedOptionalArgumentThunk().Force(NewEvaluationContext())
	if err != nil || value.Kind() != KindNull {
		t.Fatalf("omitted optional thunk = %v, %v; want null", value, err)
	}
}


func TestPrepareCallableArgumentFrameNormalizesBothCallableShapes(t *testing.T) {
	parameters := []callParameter{
		{name: "required"},
		{name: "optional", optional: true},
	}
	for _, test := range []struct {
		name string
		args []*Thunk
		wantSupplied []bool
	}{
		{name: "both supplied", args: []*Thunk{
			NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil }),
			NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(2), nil }),
		}, wantSupplied: []bool{true, true}},
		{name: "optional omitted by short arity", args: []*Thunk{
			NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil }),
		}, wantSupplied: []bool{true, false}},
		{name: "optional omitted by nil slot", args: []*Thunk{
			NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil }), nil,
		}, wantSupplied: []bool{true, false}},
	} {
		t.Run(test.name, func(t *testing.T) {
			frame, err := prepareCallableArgumentFrame(parameters, test.args, "sample")
			if err != nil { t.Fatal(err) }
			if len(frame.Thunks) != 2 || len(frame.Supplied) != 2 {
				t.Fatalf("frame dimensions = %d/%d, want 2/2", len(frame.Thunks), len(frame.Supplied))
			}
			for i, want := range test.wantSupplied {
				if frame.Supplied[i] != want { t.Fatalf("supplied[%d] = %v, want %v", i, frame.Supplied[i], want) }
				if frame.Thunks[i] == nil { t.Fatalf("thunks[%d] is nil", i) }
			}
			if !frame.Supplied[1] {
				value, err := frame.Thunks[1].Force(NewEvaluationContext())
				if err != nil || value.Kind() != KindNull {
					t.Fatalf("omitted optional frame value = %v, %v", value, err)
				}
			}
		})
	}
}

func TestPrepareCallableArgumentFrameRejectsInvalidArityWithoutForcing(t *testing.T) {
	for _, test := range []struct {
		name string
		parameters []callParameter
		args []*Thunk
	}{
		{name: "missing required", parameters: []callParameter{{name: "required"}}, args: nil},
		{name: "too many", parameters: []callParameter{{name: "only"}}, args: []*Thunk{
			NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil }),
			NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil }),
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := prepareCallableArgumentFrame(test.parameters, test.args, "sample"); !errors.Is(err, ErrInvalidArity) {
				t.Fatalf("frame error = %v, want ErrInvalidArity", err)
			}
		})
	}
}
