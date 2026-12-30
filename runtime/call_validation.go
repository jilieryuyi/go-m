package runtime

import (
	"github.com/jilieryuyi/go-m/semantic"
)

// omittedOptionalArgumentThunk represents an omitted optional argument.
// Keeping this constructor shared prevents Closure and NativeFunction from
// assigning different evaluation semantics to omitted parameters.
func omittedOptionalArgumentThunk() *Thunk {
	return NewThunk(func(*EvaluationContext) (Value, error) {
		return NullValue(), nil
	})
}

// argumentValidationError builds the callable-specific error for a rejected
// argument. A nil cause denotes a semantic type mismatch; a non-nil cause is
// returned by a host-supplied validator.
type argumentValidationError func(value Value, cause error) error

// validatedArgumentThunk applies callable parameter validation lazily. The
// source thunk is forced only when the parameter is read, and memoization is
// inherited from the outer thunk.
func validatedArgumentThunk(
	source *Thunk,
	expected *semantic.Type,
	validate func(Value) error,
	reject argumentValidationError,
) *Thunk {
	return validatedArgumentThunkWithMatcher(source, expected, validate, reject, valueMatchesType)
}

// validatedNativeArgumentThunk uses the native-argument admission policy at
// both validation boundaries: eager argument binding and the later lazy force.
// Without this shared matcher, a lazy native call can pass initial admission
// and then replay a table pipeline when its validated thunk rechecks the
// complete table value after cancellation.
func validatedNativeArgumentThunk(
	source *Thunk,
	expected *semantic.Type,
	validate func(Value) error,
	reject argumentValidationError,
) *Thunk {
	return validatedArgumentThunkWithMatcher(source, expected, validate, reject, valueMatchesNativeArgumentType)
}

type argumentTypeMatcher func(Value, semantic.Type, *EvaluationContext) (bool, error)

func validatedArgumentThunkWithMatcher(
	source *Thunk,
	expected *semantic.Type,
	validate func(Value) error,
	reject argumentValidationError,
	match argumentTypeMatcher,
) *Thunk {
	return NewThunk(func(context *EvaluationContext) (Value, error) {
		value, err := source.Force(context)
		if err != nil {
			return Value{}, err
		}
		if validate != nil {
			if err := validate(value); err != nil {
				return Value{}, reject(value, err)
			}
		}
		if expected != nil {
			matches, err := match(value, *expected, context)
			if err != nil {
				return Value{}, err
			}
			if !matches {
				return Value{}, reject(value, nil)
			}
		}
		return value, nil
	})
}


 
// checkInvocationContext rejects calls whose host evaluation context has been
// canceled, except while an active callback-completion scope owns nested work.
// The owner observes cancellation immediately after committing its callback.
func checkInvocationContext(context *EvaluationContext) error {
	if context == nil || context.postCancellationDeferred() {
		// Once a stateful callback has started, its owner must be able to finish
		// the complete nested M expression and commit the callback result. The
		// owner observes cancellation immediately after leaving this scope.
		return nil
	}
	return context.HostContext().Err()
}
