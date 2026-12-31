package runtime

import (
	"errors"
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
	if err := context.chargeBytes(count * valueSize); err != nil {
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

// invokeHostFunctionWithScopedBudgetedArg reserves a one-value callback tuple
// for a blocking operator whose temporary state is released before returning.
// Unlike the general budgeted helper, the tuple is refunded on success, error,
// or panic.
func invokeHostFunctionWithScopedBudgetedArg(function, argument Value, context *EvaluationContext, operation string) (result Value, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	arguments := [1]Value{argument}
	if err := reserveCallbackArgumentBytes(context, 1, operation); err != nil {
		return Value{}, err
	}
	slotBytes := int64(unsafe.Sizeof(Value{}))
	defer func() {
		if !context.releaseBytes(slotBytes) {
			refundErr := fmt.Errorf("%s arguments: temporary callback tuple release failed", operation)
			if resultErr == nil {
				result = Value{}
				resultErr = refundErr
			} else {
				resultErr = errors.Join(resultErr, refundErr)
			}
		}
	}()
	return invokeHostFunction(function, arguments[:], context)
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

// invokeMFunctionWithScopedBudgetedArg reserves a one-value callback tuple
// whose lifetime is limited to the invocation. Use it when the owning operator
// releases callback arguments together with its invocation-local temporary state.
func invokeMFunctionWithScopedBudgetedArg(function, argument Value, context *EvaluationContext, operation string) (result Value, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	arguments := [1]Value{argument}
	if err := reserveCallbackArgumentBytes(context, 1, operation); err != nil {
		return Value{}, err
	}
	slotBytes := int64(unsafe.Sizeof(Value{}))
	defer func() {
		if !context.releaseBytes(slotBytes) {
			refundErr := fmt.Errorf("%s arguments: temporary callback tuple release failed", operation)
			if resultErr == nil {
				result = Value{}
				resultErr = refundErr
			} else {
				resultErr = errors.Join(resultErr, refundErr)
			}
		}
	}()
	return invokeMFunction(function, arguments[:], context)
}

// invokeMFunctionWithBudgetedArgs2 reserves a two-value tuple before invoking
// an M callback, keeping host and interpreted callback accounting consistent.
func invokeMFunctionWithBudgetedArgs2(function, first, second Value, context *EvaluationContext, operation string) (Value, error) {
	arguments := [2]Value{first, second}
	return invokeBudgetedCallback(arguments[:], context, operation, func(args []Value, ctx *EvaluationContext) (Value, error) {
		return invokeMFunction(function, args, ctx)
	})
}

// invokeMFunctionWithScopedBudgetedArgs2 reserves a two-value callback tuple
// for a blocking operator whose enclosing operation releases all temporary
// working-set charges before returning. Unlike the general budgeted helper,
// this tuple is refunded on success, error, or panic.
func invokeMFunctionWithScopedBudgetedArgs2(function, first, second Value, context *EvaluationContext, operation string) (result Value, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	arguments := [2]Value{first, second}
	if err := reserveCallbackArgumentBytes(context, int64(len(arguments)), operation); err != nil {
		return Value{}, err
	}
	slotBytes := int64(len(arguments)) * int64(unsafe.Sizeof(Value{}))
	defer func() {
		if !context.releaseBytes(slotBytes) {
			refundErr := fmt.Errorf("%s arguments: temporary callback tuple release failed", operation)
			if resultErr == nil {
				result = Value{}
				resultErr = refundErr
			} else {
				resultErr = errors.Join(resultErr, refundErr)
			}
		}
	}()
	return invokeMFunction(function, arguments[:], context)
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
