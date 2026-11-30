package runtime

import "fmt"

// listSliceFunctions implements count-based slicing operations. Predicate
// overloads are intentionally kept out until callable-predicate semantics
// have dedicated conformance coverage.
func listSliceFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("List.Take", []string{"list", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[1], "List.Take count")
			if err != nil { return Value{}, err }
			if count > int64(len(items)) { count = int64(len(items)) }
			return ListValue(items[:int(count)]...), nil
		}),
		stdlibFunction("List.Skip", []string{"list", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[1], "List.Skip count")
			if err != nil { return Value{}, err }
			if count > int64(len(items)) { count = int64(len(items)) }
			return ListValue(items[int(count):]...), nil
		}),
		stdlibFunctionWithOptional("List.Range", []string{"list", "offset", "count"}, []int{2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			offset, err := listCountArgument(a[1], "List.Range offset")
			if err != nil { return Value{}, err }
			if offset > int64(len(items)) { return Value{}, fmt.Errorf("List.Range offset %d exceeds list length %d", offset, len(items)) }
			end := int64(len(items))
			if len(a) > 2 && a[2].Kind() != KindNull {
				count, countErr := listCountArgument(a[2], "List.Range count")
				if countErr != nil { return Value{}, countErr }
				if count < end-offset { end = offset + count }
			}
			return ListValue(items[int(offset):int(end)]...), nil
		}),
	}
}
