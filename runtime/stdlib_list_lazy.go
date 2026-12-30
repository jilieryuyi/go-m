package runtime

import (
	"errors"
	"fmt"
)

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
				if list.Kind() != KindList {
					return Value{}, fmt.Errorf("%w: List.First expects a list", ErrTypeMismatch)
				}
				item, itemErr := list.ListItem(context, 0)
				if errors.Is(itemErr, ErrListIndexOutOfRange) {
					return arguments[1].Force(context)
				}
				return item, itemErr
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
				if list.Kind() != KindList {
					return Value{}, fmt.Errorf("%w: List.Last expects a list", ErrTypeMismatch)
				}
				length, lengthErr := list.ListLengthWithContext(context)
				if lengthErr != nil {
					return Value{}, fmt.Errorf("List.Last: %w", lengthErr)
				}
				if length == 0 {
					return arguments[1].Force(context)
				}
				return list.ListItem(context, length-1)
			},
		},
		{
			Name: "List.Single",
			Parameters: []NativeParameter{{Name: "list"}},
			Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
				list, err := arguments[0].Force(context)
				if err != nil { return Value{}, fmt.Errorf("List.Single list: %w", err) }
				if list.Kind() != KindList { return Value{}, fmt.Errorf("%w: List.Single expects a list", ErrTypeMismatch) }
				if length, known := list.ListLength(); known {
					if length != 1 { return Value{}, fmt.Errorf("List.Single: expected exactly one item, found %d", length) }
					return list.ListItem(context, 0)
				}
				first, firstErr := list.ListItem(context, 0)
				if errors.Is(firstErr, ErrListIndexOutOfRange) { return Value{}, fmt.Errorf("List.Single: expected exactly one item, found none") }
				if firstErr != nil { return Value{}, firstErr }
				_, secondErr := list.ListItem(context, 1)
				if errors.Is(secondErr, ErrListIndexOutOfRange) { return first, nil }
				if secondErr != nil { return Value{}, secondErr }
				return Value{}, fmt.Errorf("List.Single: expected exactly one item, found at least 2")
			},
		},
		{
			Name: "List.SingleOrDefault",
			Parameters: []NativeParameter{{Name: "list"}, {Name: "defaultValue", Optional: true}},
			Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
				list, err := arguments[0].Force(context)
				if err != nil { return Value{}, fmt.Errorf("List.SingleOrDefault list: %w", err) }
				if list.Kind() != KindList { return Value{}, fmt.Errorf("%w: List.SingleOrDefault expects a list", ErrTypeMismatch) }
				if length, known := list.ListLength(); known {
					if length == 0 { return arguments[1].Force(context) }
					if length > 1 { return Value{}, fmt.Errorf("List.SingleOrDefault: expected at most one item, found %d", length) }
					return list.ListItem(context, 0)
				}
				first, firstErr := list.ListItem(context, 0)
				if errors.Is(firstErr, ErrListIndexOutOfRange) { return arguments[1].Force(context) }
				if firstErr != nil { return Value{}, firstErr }
				if _, secondErr := list.ListItem(context, 1); errors.Is(secondErr, ErrListIndexOutOfRange) { return first, nil } else if secondErr != nil { return Value{}, secondErr }
				return Value{}, fmt.Errorf("List.SingleOrDefault: expected at most one item, found at least 2")
			},
		},
	}
}
