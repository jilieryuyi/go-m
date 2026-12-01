package runtime

import "fmt"

// listLazyFunctions contains list accessors that preserve demand-driven
// evaluation of both the list elements and optional fallback expressions.
func listLazyFunctions() []*NativeFunction {
	return []*NativeFunction{
		{
			Name: "List.First",
			Parameters: []NativeParameter{
				{Name: "list"},
				{Name: "defaultValue", Optional: true},
			},
			Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
				list, err := arguments[0].Force(context)
				if err != nil {
					return Value{}, fmt.Errorf("List.First list: %w", err)
				}
				length, ok := list.ListLength()
				if !ok {
					return Value{}, fmt.Errorf("%w: List.First expects a list", ErrTypeMismatch)
				}
				if length == 0 {
					return arguments[1].Force(context)
				}
				return list.ListItem(context, 0)
			},
		},
		{
			Name: "List.Last",
			Parameters: []NativeParameter{
				{Name: "list"},
				{Name: "defaultValue", Optional: true},
			},
			Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
				list, err := arguments[0].Force(context)
				if err != nil {
					return Value{}, fmt.Errorf("List.Last list: %w", err)
				}
				length, ok := list.ListLength()
				if !ok {
					return Value{}, fmt.Errorf("%w: List.Last expects a list", ErrTypeMismatch)
				}
				if length == 0 {
					return arguments[1].Force(context)
				}
				return list.ListItem(context, length-1)
			},
		},
		{
			Name: "List.Single",
			Parameters: []NativeParameter{
				{Name: "list"},
				{Name: "defaultValue", Optional: true},
			},
			Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
				list, err := arguments[0].Force(context)
				if err != nil {
					return Value{}, fmt.Errorf("List.Single list: %w", err)
				}
				length, ok := list.ListLength()
				if !ok {
					return Value{}, fmt.Errorf("%w: List.Single expects a list", ErrTypeMismatch)
				}
				switch length {
				case 0:
					return arguments[1].Force(context)
				case 1:
					return list.ListItem(context, 0)
				default:
					return Value{}, fmt.Errorf("List.Single: expected exactly one item, found %d", length)
				}
			},
		},
	}
}
