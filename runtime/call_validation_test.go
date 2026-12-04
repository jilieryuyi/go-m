package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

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
