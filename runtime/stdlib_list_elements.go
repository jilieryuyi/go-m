package runtime

import (
	"errors"
	"fmt"
)

// listElementFunctions implements the scalar accessors in the M List module.
// First and Item are demand-driven; Last must determine the end of a dynamic
// list before it can identify the final element.
func listElementFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunctionWithOptional("List.First", []string{"list", "default"}, []int{1}, func(args []Value, context *EvaluationContext) (Value, error) {
			if len(args) < 1 {
				return Value{}, fmt.Errorf("%w: List.First got %d argument(s), want 1..2", ErrInvalidArity, len(args))
			}
			if args[0].Kind() != KindList {
				return Value{}, fmt.Errorf("List.First: %w", ErrTypeMismatch)
			}
			if context == nil {
				context = NewEvaluationContext()
			}
			item, err := args[0].ListItem(context, 0)
			if err == nil {
				return item, nil
			}
			if errors.Is(err, ErrListIndexOutOfRange) && len(args) > 1 {
				return args[1], nil
			}
			return Value{}, fmt.Errorf("List.First: %w", err)
		}),
		stdlibFunctionWithOptional("List.Last", []string{"list", "default"}, []int{1}, func(args []Value, context *EvaluationContext) (Value, error) {
			if len(args) < 1 {
				return Value{}, fmt.Errorf("%w: List.Last got %d argument(s), want 1..2", ErrInvalidArity, len(args))
			}
			if args[0].Kind() != KindList {
				return Value{}, fmt.Errorf("List.Last: %w", ErrTypeMismatch)
			}
			if context == nil {
				context = NewEvaluationContext()
			}
			length, err := args[0].ListLengthWithContext(context)
			if err != nil {
				return Value{}, fmt.Errorf("List.Last length: %w", err)
			}
			if length == 0 {
				if len(args) > 1 {
					return args[1], nil
				}
				return Value{}, fmt.Errorf("List.Last: %w", ErrListIndexOutOfRange)
			}
			item, err := args[0].ListItem(context, length-1)
			if err != nil {
				return Value{}, fmt.Errorf("List.Last item %d: %w", length-1, err)
			}
			return item, nil
		}),
		stdlibFunction("List.Item", []string{"list", "index"}, nil, func(args []Value, context *EvaluationContext) (Value, error) {
			if len(args) < 2 {
				return Value{}, fmt.Errorf("%w: List.Item got %d argument(s), want 2", ErrInvalidArity, len(args))
			}
			if args[0].Kind() != KindList {
				return Value{}, fmt.Errorf("List.Item list: %w", ErrTypeMismatch)
			}
			index, err := listCountArgument(args[1], "List.Item index")
			if err != nil {
				return Value{}, err
			}
			if context == nil {
				context = NewEvaluationContext()
			}
			item, err := args[0].ListItem(context, index)
			if err != nil {
				return Value{}, fmt.Errorf("List.Item index %d: %w", index, err)
			}
			return item, nil
		}),
	}
}
