package runtime

import (
	"fmt"
	"unsafe"
)

// reserveCallbackArgumentBytes charges the actual Go Value slot size so
// callback tuples follow the same accounting basis as Value slice growth.
func reserveCallbackArgumentBytes(context *EvaluationContext, count int64, operation string) error {
	if count <= 0 {
		return nil
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	valueSize := int64(unsafe.Sizeof(Value{}))
	if valueSize <= 0 || count > maxInt64/valueSize {
		return fmt.Errorf("%s argument size overflow", operation)
	}
	if err := context.consumeBytes(count * valueSize); err != nil {
		return fmt.Errorf("%s arguments: %w", operation, err)
	}
	return nil
}

// invokeHostFunctionWithBudgetedArg reserves the temporary argument tuple
// before constructing it. The tuple is scoped to one callback invocation.
func invokeHostFunctionWithBudgetedArg(function, argument Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveCallbackArgumentBytes(context, 1, operation); err != nil {
		return Value{}, err
	}
	arguments := [1]Value{argument}
	return invokeHostFunction(function, arguments[:], context)
}

// invokeHostFunctionWithBudgetedArgs2 is the shared two-argument host callback
// boundary used by table comparers and other runtime operations. Reserving
// first prevents callbacks from running when their argument tuple cannot be
// admitted by the active evaluation budget.
func invokeHostFunctionWithBudgetedArgs2(function, first, second Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveCallbackArgumentBytes(context, 2, operation); err != nil {
		return Value{}, err
	}
	arguments := [2]Value{first, second}
	return invokeHostFunction(function, arguments[:], context)
}

// invokeMFunctionWithBudgetedArg is the M-function counterpart of the
// host-function helper. Reserve the temporary tuple before entering M code.
func invokeMFunctionWithBudgetedArg(function, argument Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveCallbackArgumentBytes(context, 1, operation); err != nil {
		return Value{}, err
	}
	arguments := [1]Value{argument}
	return invokeMFunction(function, arguments[:], context)
}

// invokeMFunctionWithBudgetedArgs2 reserves a two-value tuple before invoking
// an M callback, keeping host and interpreted callback accounting consistent.
func invokeMFunctionWithBudgetedArgs2(function, first, second Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveCallbackArgumentBytes(context, 2, operation); err != nil {
		return Value{}, err
	}
	arguments := [2]Value{first, second}
	return invokeMFunction(function, arguments[:], context)
}

// invokeHostFunctionWithBudgetedArgs3 reserves a three-value tuple before
// invoking a host or interpreted callback.
func invokeHostFunctionWithBudgetedArgs3(function, first, second, third Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveCallbackArgumentBytes(context, 3, operation); err != nil {
		return Value{}, err
	}
	arguments := [3]Value{first, second, third}
	return invokeHostFunction(function, arguments[:], context)
}

// invokeMFunctionWithBudgetedArgs3 is the interpreted-function counterpart
// for callbacks that receive three values. Keep tuple admission ahead of
// invocation, just as the host-function helper does for Table.ReplaceValue.
func invokeMFunctionWithBudgetedArgs3(function, first, second, third Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveCallbackArgumentBytes(context, 3, operation); err != nil {
		return Value{}, err
	}
	arguments := [3]Value{first, second, third}
	return invokeMFunction(function, arguments[:], context)
}
