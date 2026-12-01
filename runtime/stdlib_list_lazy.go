package runtime

import "fmt"

// listLazyFunctions contains List intrinsics whose optional fallback values
// are evaluated only when the list has no element to return.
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
				items, err := list.ListWithContext(context)
				if err != nil {
					return Value{}, fmt.Errorf("List.First: %w", err)
				}
				if len(items) != 0 {
					return items[0], nil
				}
				return arguments[1].Force(context)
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
				items, err := list.ListWithContext(context)
				if err != nil {
					return Value{}, fmt.Errorf("List.Last: %w", err)
				}
				if len(items) != 0 {
					return items[len(items)-1], nil
				}
				return arguments[1].Force(context)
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
				items, err := list.ListWithContext(context)
				if err != nil {
					return Value{}, fmt.Errorf("List.Single: %w", err)
				}
				switch len(items) {
				case 0:
					return arguments[1].Force(context)
				case 1:
					return items[0], nil
				default:
					return Value{}, fmt.Errorf("List.Single: expected exactly one item, found %d", len(items))
				}
			},
		},
	}
}
