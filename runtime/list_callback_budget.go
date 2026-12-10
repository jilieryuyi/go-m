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

// invokeBudgetedCallback is the single admission boundary for eager callback
// tuples. The caller supplies a fixed-size stack-backed tuple; this helper
// charges its slots before any user callback is entered. Once entered, the
// charge is intentionally retained on success, error, or panic.
func invokeBudgetedCallback(arguments []Value, context *EvaluationContext, operation string, invoke func([]Value, *EvaluationContext) (Value, error)) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := reserveCallbackArgumentBytes(context, int64(len(arguments)), operation); err != nil {
		return Value{}, err
	}
	return invoke(arguments, context)
}

// invokeHostFunctionWithBudgetedArg reserves the temporary argument tuple
// before entering host code. The tuple is scoped to one callback invocation.
func invokeHostFunctionWithBudgetedArg(function, argument Value, context *EvaluationContext, operation string) (Value, error) {
	arguments := [1]Value{argument}
	return invokeBudgetedCallback(arguments[:], context, operation, func(args []Value, ctx *EvaluationContext) (Value, error) {
		return invokeHostFunction(function, args, ctx)
	})
}

// invokeHostFunctionWithBudgetedArgs2 is the shared two-argument host callback
// boundary used by table comparers and other runtime operations.
func invokeHostFunctionWithBudgetedArgs2(function, first, second Value, context *EvaluationContext, operation string) (Value, error) {
	arguments := [2]Value{first, second}
	return invokeBudgetedCallback(arguments[:], context, operation, func(args []Value, ctx *EvaluationContext) (Value, error) {
		return invokeHostFunction(function, args, ctx)
	})
}

// invokeMFunctionWithBudgetedArg is the M-function counterpart of the
// host-function helper. Reserve the temporary tuple before entering M code.
func invokeMFunctionWithBudgetedArg(function, argument Value, context *EvaluationContext, operation string) (Value, error) {
	arguments := [1]Value{argument}
	return invokeBudgetedCallback(arguments[:], context, operation, func(args []Value, ctx *EvaluationContext) (Value, error) {
		return invokeMFunction(function, args, ctx)
	})
}

// invokeMFunctionWithBudgetedArgs2 reserves a two-value tuple before invoking
// an M callback, keeping host and interpreted callback accounting consistent.
func invokeMFunctionWithBudgetedArgs2(function, first, second Value, context *EvaluationContext, operation string) (Value, error) {
	arguments := [2]Value{first, second}
	return invokeBudgetedCallback(arguments[:], context, operation, func(args []Value, ctx *EvaluationContext) (Value, error) {
		return invokeMFunction(function, args, ctx)
	})
}

// invokeHostFunctionWithBudgetedArgs3 reserves a three-value tuple before
// invoking a host callback.
func invokeHostFunctionWithBudgetedArgs3(function, first, second, third Value, context *EvaluationContext, operation string) (Value, error) {
	arguments := [3]Value{first, second, third}
	return invokeBudgetedCallback(arguments[:], context, operation, func(args []Value, ctx *EvaluationContext) (Value, error) {
		return invokeHostFunction(function, args, ctx)
	})
}

// invokeMFunctionWithBudgetedArgs3 is the interpreted-function counterpart
// for callbacks that receive three values.
func invokeMFunctionWithBudgetedArgs3(function, first, second, third Value, context *EvaluationContext, operation string) (Value, error) {
	arguments := [3]Value{first, second, third}
	return invokeBudgetedCallback(arguments[:], context, operation, func(args []Value, ctx *EvaluationContext) (Value, error) {
		return invokeMFunction(function, args, ctx)
	})
}
