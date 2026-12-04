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
			matches, err := valueMatchesType(value, *expected, context)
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
// canceled. It is used both before dispatch and before publishing a result.
func checkInvocationContext(context *EvaluationContext) error {
	if context == nil {
		return nil
	}
	return context.HostContext().Err()
}
