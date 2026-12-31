package runtime

import (
	"fmt"
	"unsafe"
)

const maxStandardListSize int64 = 10_000_000

// listAdditionalFunctions contains list intrinsics that are kept separate from
// the initial List module block to make subsequent conformance work easier to
// review.
func listAdditionalFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunctionWithOptional("List.MaxN", []string{"list", "countOrCondition", "comparisonCriteria", "includeNulls"}, []int{2, 3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria, includeNulls := NullValue(), NullValue()
			if len(a) > 2 {
				criteria = a[2]
			}
			if len(a) > 3 {
				includeNulls = a[3]
			}
			return listTopNValue(a[0], a[1], criteria, includeNulls, ctx, true, "List.MaxN")
		}),
		stdlibFunctionWithOptional("List.MinN", []string{"list", "countOrCondition", "comparisonCriteria", "includeNulls"}, []int{2, 3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria, includeNulls := NullValue(), NullValue()
			if len(a) > 2 {
				criteria = a[2]
			}
			if len(a) > 3 {
				includeNulls = a[3]
			}
			return listTopNValue(a[0], a[1], criteria, includeNulls, ctx, false, "List.MinN")
		}),
		stdlibFunctionWithOptional("List.Max", []string{"list", "default", "comparisonCriteria", "includeNulls"}, []int{1, 2, 3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria, includeNulls := NullValue(), NullValue()
			if len(a) > 2 {
				criteria = a[2]
			}
			if len(a) > 3 {
				includeNulls = a[3]
			}
			defaultValue := NullValue()
			if len(a) > 1 {
				defaultValue = a[1]
			}
			return listExtremeValue(a[0], defaultValue, criteria, includeNulls, ctx, true, "List.Max")
		}),
		stdlibFunctionWithOptional("List.Min", []string{"list", "default", "comparisonCriteria", "includeNulls"}, []int{1, 2, 3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria, includeNulls := NullValue(), NullValue()
			if len(a) > 2 {
				criteria = a[2]
			}
			if len(a) > 3 {
				includeNulls = a[3]
			}
			defaultValue := NullValue()
			if len(a) > 1 {
				defaultValue = a[1]
			}
			return listExtremeValue(a[0], defaultValue, criteria, includeNulls, ctx, false, "List.Min")
		}),
		stdlibFunction("List.Buffer", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listBufferValue(a[0], ctx)
		}),
		stdlibFunction("List.RemoveItems", []string{"list", "values"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listRemoveItemsValue(a[0], a[1], ctx)
		}),
		stdlibFunction("List.IsEmpty", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listIsEmptyValue(a[0], ctx)
		}),
		stdlibFunction("List.IsDistinct", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listIsDistinctValue(a[0], ctx)
		}),
		stdlibFunction("List.Count", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listCountValue(a[0], ctx)
		}),
		stdlibFunction("List.NonNullCount", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listNonNullCountValue(a[0], ctx)
		}),
		stdlibFunction("List.Repeat", []string{"item", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			count, err := standardListCount(a[1], "List.Repeat count")
			if err != nil {
				return Value{}, err
			}
			if ctx == nil {
				ctx = NewEvaluationContext()
			}
			// Reserve logical items and a conservative backing-slice estimate before allocation.
			if err := ctx.consumeResources(count, count*24); err != nil {
				return Value{}, fmt.Errorf("List.Repeat: %w", err)
			}
			items := make([]Value, int(count))
			for i := range items {
				items[i] = a[0]
			}
			return listValueOwned(items), nil
		}),
	}
}

func listCountValue(list Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Count: %w", ErrTypeMismatch)
	}
	// A known length does not require forcing any element, preserving M's
	// lazy-list behavior for lists whose cardinality is already available.
	if length, known := list.ListLength(); known {
		return NumberFromInt64(length), nil
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Count: %w", err)
	}
	defer iterator.Close()
	var count int64
	for {
		_, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("List.Count item %d: %w", count, nextErr)
		}
		if !ok {
			return NumberFromInt64(count), nil
		}
		if count == int64(^uint64(0)>>1) {
			return Value{}, fmt.Errorf("List.Count: count overflow")
		}
		count++
	}
}

func listNonNullCountValue(list Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.NonNullCount: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.NonNullCount: %w", err)
	}
	defer iterator.Close()
	var count int64
	var index int64
	for {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("List.NonNullCount item %d: %w", index, nextErr)
		}
		if !ok {
			return NumberFromInt64(count), nil
		}
		if item.Kind() != KindNull {
			if count == int64(^uint64(0)>>1) {
				return Value{}, fmt.Errorf("List.NonNullCount: count overflow")
			}
			count++
		}
		index++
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

// listIsEmptyValue checks only the first item. A known list length avoids
// forcing any element; a generated list requires at most one item request.
func listIsEmptyValue(list Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.IsEmpty: %w", ErrTypeMismatch)
	}
	if length, known := list.ListLength(); known {
		return LogicalValue(length == 0), nil
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.IsEmpty: %w", err)
	}
	defer iterator.Close()
	_, ok, err := iterator.NextWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("List.IsEmpty first item: %w", err)
	}
	return LogicalValue(!ok), nil
}

// listIsDistinctValue short-circuits on the first duplicate while preserving
// M structural equality for list and record values. The set's comparison
// cursor advances only after successful comparisons, so transient failures
// remain retryable under a later evaluation context.
func listIsDistinctValue(list Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.IsDistinct: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.IsDistinct: %w", err)
	}
	defer iterator.Close()
	seen := &listValueSet{}
	var index int64
	for {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("List.IsDistinct item %d: %w", index, nextErr)
		}
		if !ok {
			return LogicalValue(true), nil
		}
		cursor := 0
		duplicate, compareErr := seen.contains(item, context, &cursor)
		if compareErr != nil {
			return Value{}, fmt.Errorf("List.IsDistinct item %d comparison %d: %w", index, cursor, compareErr)
		}
		if duplicate {
			return LogicalValue(false), nil
		}
		snapshot, snapshotErr := snapshotDistinctValue(item, context)
		if snapshotErr != nil {
			return Value{}, fmt.Errorf("List.IsDistinct item %d snapshot: %w", index, snapshotErr)
		}
		if err := seen.addWithContext(snapshot, context, fmt.Sprintf("List.IsDistinct item %d", index)); err != nil {
			return Value{}, err
		}
		index++
	}
}

// listBufferValue eagerly consumes the outer list into an independent eager
// list. Nested list/record values remain shallow, matching List.Buffer's
// shallow buffering contract.
func listBufferValue(list Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Buffer: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Buffer: %w", err)
	}
	defer iterator.Close()
	items := make([]Value, 0)
	for index := int64(0); ; index++ {
		// List.Buffer owns the retained output, so do not charge the source
		// generator's memoization cache as a second owner. Commit a completed
		// callback result so a later output-budget failure or cancellation can
		// retry this item without rerunning its producer.
		item, ok, nextErr := iterator.NextWithContextCommitCallbackResultWithoutCacheCharge(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("List.Buffer item %d: %w", index, nextErr)
		}
		if !ok {
			break
		}
		if int64(len(items)) >= maxStandardListSize {
			return Value{}, fmt.Errorf("List.Buffer exceeds the runtime allocation limit (%d)", maxStandardListSize)
		}
		// Buffer creates a second backing store in addition to the source.
		// Account for both the replacement backing array and the logical item
		// before append. The old backing array remains live while it is copied.
		items, err = growBudgetedValueSlice(items, context, "List.Buffer")
		if err != nil {
			return Value{}, fmt.Errorf("List.Buffer item %d: %w", index, err)
		}
		if err := context.consumeBytes(int64(unsafe.Sizeof(Value{}))); err != nil {
			return Value{}, fmt.Errorf("List.Buffer item %d: %w", index, err)
		}
		items = append(items, item)
	}
	// The slice is freshly allocated and exclusively owned here. Constructing
	// the Value directly avoids ListValue's defensive copy while preserving
	// the public constructor's copy-on-input contract.
	return listValueOwned(items), nil
}
