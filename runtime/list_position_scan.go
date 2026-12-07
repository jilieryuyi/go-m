package runtime

import (
	"errors"
	"fmt"
)

// listPositionOccurrence validates and normalizes the occurrence argument.
func listPositionOccurrence(value Value, operation string) (int64, error) {
	mode := int64(0)
	if value.Kind() != KindNull {
		number, ok := value.Number()
		if !ok || !number.IsInt() || !number.Num().IsInt64() {
			return 0, fmt.Errorf("%s occurrence must be Occurrence.First, Occurrence.Last, or Occurrence.All", operation)
		}
		mode = number.Num().Int64()
	}
	if mode < 0 || mode > 2 {
		return 0, fmt.Errorf("%s unsupported occurrence %d", operation, mode)
	}
	return mode, nil
}

// listScanMatchingPositions owns the common iterator lifecycle and occurrence
// semantics for List.PositionOf and List.PositionOfAny.
func listScanMatchingPositions(list Value, mode int64, operation string, context *EvaluationContext, matchesItem func(Value) (bool, error)) (result Value, resultErr error) {
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("%s: %w", operation, err)
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("%s source iterator close: %w", operation, closeErr))
		}
	}()

	var last int64 = -1
	foundAny := false
	var positions []Value
	for index := int64(0); ; index++ {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("%s item %d: %w", operation, index, nextErr)
		}
		if !ok {
			if !foundAny {
				return NumberFromInt64(-1), nil
			}
			if mode == 2 {
				return Value{kind: KindList, list: positions}, nil
			}
			return NumberFromInt64(last), nil
		}
		matched, matchErr := matchesItem(item)
		if matchErr != nil {
			return Value{}, fmt.Errorf("%s item %d: %w", operation, index, matchErr)
		}
		if !matched {
			continue
		}
		foundAny = true
		switch mode {
		case 0:
			return NumberFromInt64(index), nil
		case 1:
			last = index
		case 2:
			// Charge the logical output slot and any replacement backing array
			// before append. append's implicit growth would otherwise allocate
			// memory that is invisible to the evaluation byte budget.
			growthBytes, nextCapacity, growthErr := listValueSetSliceGrowthBytes(len(positions), cap(positions))
			if growthErr != nil {
				return Value{}, fmt.Errorf("%s result capacity: %w", operation, growthErr)
			}
			if err := reserveListOutputBytes(context, 1, operation); err != nil {
				return Value{}, err
			}
			if growthBytes != 0 {
				if err := context.consumeBytes(growthBytes); err != nil {
					return Value{}, fmt.Errorf("%s result allocation: %w", operation, err)
				}
				grown := make([]Value, len(positions), nextCapacity)
				copy(grown, positions)
				positions = grown
			}
			positions = append(positions, NumberFromInt64(index))
		}
	}
}
