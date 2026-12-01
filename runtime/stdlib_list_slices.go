package runtime

import (
	"fmt"
	"math/big"
)

// listReverseView returns a lazy reverse view without forcing source elements.
func listReverseView(source Value, length int64) Value {
	if source.listRange != nil {
		if length == 0 { return numericRangeValue(source.listRange.start, 0) }
		delta := new(big.Int).Mul(big.NewInt(length-1), source.listRange.step)
		last := new(big.Int).Add(source.listRange.start, delta)
		step := new(big.Int).Neg(source.listRange.step)
		return numericRangeValueStep(last, step, length)
	}
	thunks := make([]*Thunk, int(length))
	for i := int64(0); i < length; i++ {
		index := length - 1 - i
		thunks[int(i)] = NewThunk(func(context *EvaluationContext) (Value, error) {
			return source.ListItem(context, index)
		})
	}
	return lazyListValue(thunks)
}

// listSliceView returns a lazy view over a contiguous range of a source list.
// Elements are not forced until the returned list item is demanded.
func listSliceView(source Value, start, count int64) Value {
	if source.listRange != nil {
		delta := new(big.Int).Mul(big.NewInt(start), source.listRange.step)
		first := new(big.Int).Add(source.listRange.start, delta)
		return numericRangeValueStep(first, source.listRange.step, count)
	}
	thunks := make([]*Thunk, int(count))
	for offset := int64(0); offset < count; offset++ {
		index := start + offset
		thunks[int(offset)] = NewThunk(func(context *EvaluationContext) (Value, error) {
			return source.ListItem(context, index)
		})
	}
	return lazyListValue(thunks)
}

func listSliceCount(value Value, label string) (int64, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || number.Sign() < 0 {
		return 0, fmt.Errorf("%w: %s must be a non-negative integer", ErrTypeMismatch, label)
	}
	if !number.Num().IsInt64() {
		return 0, fmt.Errorf("%s is too large", label)
	}
	return number.Num().Int64(), nil
}

// listSliceFunctions implements common List slicing operations as lazy views.
func listSliceFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("List.FirstN", []string{"list", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			length, ok := a[0].ListLength()
			if !ok { return Value{}, fmt.Errorf("%w: List.FirstN expects a list", ErrTypeMismatch) }
			count, err := listSliceCount(a[1], "List.FirstN count")
			if err != nil { return Value{}, err }
			if count > length { count = length }
			return listSliceView(a[0], 0, count), nil
		}),
		stdlibFunction("List.LastN", []string{"list", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			length, ok := a[0].ListLength()
			if !ok { return Value{}, fmt.Errorf("%w: List.LastN expects a list", ErrTypeMismatch) }
			count, err := listSliceCount(a[1], "List.LastN count")
			if err != nil { return Value{}, err }
			if count > length { count = length }
			return listSliceView(a[0], length-count, count), nil
		}),
		stdlibFunction("List.Skip", []string{"list", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			length, ok := a[0].ListLength()
			if !ok { return Value{}, fmt.Errorf("%w: List.Skip expects a list", ErrTypeMismatch) }
			count, err := listSliceCount(a[1], "List.Skip count")
			if err != nil { return Value{}, err }
			if count > length { count = length }
			return listSliceView(a[0], count, length-count), nil
		}),
		stdlibFunctionWithOptional("List.Range", []string{"list", "offset", "count"}, []int{2}, func(a []Value, _ *EvaluationContext) (Value, error) {
			length, ok := a[0].ListLength()
			if !ok { return Value{}, fmt.Errorf("%w: List.Range expects a list", ErrTypeMismatch) }
			offset, err := listSliceCount(a[1], "List.Range offset")
			if err != nil { return Value{}, err }
			if offset > length { return Value{}, fmt.Errorf("List.Range offset %d exceeds list length %d", offset, length) }
			count := length-offset
			if len(a) > 2 && a[2].Kind() != KindNull {
				count, err = listSliceCount(a[2], "List.Range count")
				if err != nil { return Value{}, err }
				if count > length-offset { count = length-offset }
			}
			return listSliceView(a[0], offset, count), nil
		}),
	}
}
