package runtime

import "fmt"

const maxStandardListSize int64 = 10_000_000

// listAdditionalFunctions contains list intrinsics that are kept separate from
// the initial List module block to make subsequent conformance work easier to
// review.
func listAdditionalFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("List.Repeat", []string{"item", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			count, err := standardListCount(a[1], "List.Repeat count")
			if err != nil {
				return Value{}, err
			}
			items := make([]Value, int(count))
			for i := range items {
				items[i] = a[0]
			}
			return ListValue(items...), nil
		}),
	}
}

func standardListCount(value Value, label string) (int64, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || number.Sign() < 0 || !number.Num().IsInt64() {
		return 0, fmt.Errorf("%w: %s must be a non-negative integer in int64 range", ErrTypeMismatch, label)
	}
	count := number.Num().Int64()
	if count > maxStandardListSize {
		return 0, fmt.Errorf("%s exceeds the runtime allocation limit (%d)", label, maxStandardListSize)
	}
	return count, nil
}
