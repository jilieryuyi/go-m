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
		stdlibFunction("List.Zip", []string{"lists"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			lists, err := a[0].ListWithContext(ctx)
			if err != nil {
				return Value{}, err
			}
			if len(lists) == 0 {
				return ListValue(), nil
			}
			columns := make([][]Value, len(lists))
			rowCount := int64(-1)
			for i, list := range lists {
				if list.Kind() != KindList {
					return Value{}, fmt.Errorf("%w: List.Zip input %d must be a list", ErrTypeMismatch, i)
				}
				columns[i], err = list.ListWithContext(ctx)
				if err != nil {
					return Value{}, fmt.Errorf("List.Zip input %d: %w", i, err)
				}
				if rowCount < 0 || int64(len(columns[i])) < rowCount {
					rowCount = int64(len(columns[i]))
				}
			}
			rows := make([]Value, int(rowCount))
			for row := range rows {
				values := make([]Value, len(columns))
				for column := range columns {
					values[column] = columns[column][row]
				}
				rows[row] = ListValue(values...)
			}
			return ListValue(rows...), nil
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
