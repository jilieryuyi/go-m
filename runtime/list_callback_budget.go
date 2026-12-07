package runtime

import "fmt"

// invokeHostFunctionWithBudgetedArg reserves the temporary argument tuple
// before constructing it. The tuple is scoped to one callback invocation.
func invokeHostFunctionWithBudgetedArg(function, argument Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveListOutputBytes(context, 1, operation); err != nil {
		return Value{}, fmt.Errorf("%s arguments: %w", operation, err)
	}
	arguments := [1]Value{argument}
	return invokeHostFunction(function, arguments[:], context)
}

// invokeHostFunctionWithBudgetedArgs2 is the two-argument counterpart used by
// flattening transforms. Reserving first prevents callbacks from running when
// their argument tuple cannot be admitted by the active evaluation budget.
func invokeHostFunctionWithBudgetedArgs2(function, first, second Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveListOutputBytes(context, 2, operation); err != nil {
		return Value{}, fmt.Errorf("%s arguments: %w", operation, err)
	}
	arguments := [2]Value{first, second}
	return invokeHostFunction(function, arguments[:], context)
}
