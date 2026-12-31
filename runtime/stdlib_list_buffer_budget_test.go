package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestListBufferBudgetsBackingGrowthAndLogicalSlots(t *testing.T) {
	valueSize := int64(unsafe.Sizeof(Value{}))

	t.Run("exact one item", func(t *testing.T) {
		context := NewEvaluationContextWithLimits(nil, 10, valueSize*2)
		got, err := listBufferValue(ListValue(NumberFromInt64(7)), context)
		if err != nil {
			t.Fatalf("List.Buffer: %v", err)
		}
		items, ok := got.List()
		if !ok || len(items) != 1 || items[0].String() != "7" {
			t.Fatalf("buffered list = %v, want [7]", got)
		}
		if consumed := context.BytesConsumed(); consumed != valueSize*2 {
			t.Fatalf("bytes consumed = %d, want %d (backing array + logical slot)", consumed, valueSize*2)
		}
	})

	t.Run("reject logical slot after backing allocation", func(t *testing.T) {
		context := NewEvaluationContextWithLimits(nil, 10, valueSize*2-1)
		_, err := listBufferValue(ListValue(NumberFromInt64(7)), context)
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("List.Buffer error = %v, want byte-limit error", err)
		}
		// The one-slot backing array was actually allocated and remains
		// accounted; the logical item reservation must fail before append.
		if consumed := context.BytesConsumed(); consumed != valueSize {
			t.Fatalf("bytes consumed = %d, want backing allocation %d", consumed, valueSize)
		}
	})

	t.Run("replacement backing array", func(t *testing.T) {
		context := NewEvaluationContextWithLimits(nil, 10, valueSize*5)
		got, err := listBufferValue(ListValue(NumberFromInt64(7), NumberFromInt64(8)), context)
		if err != nil {
			t.Fatalf("List.Buffer: %v", err)
		}
		items, ok := got.List()
		if !ok || len(items) != 2 || items[0].String() != "7" || items[1].String() != "8" {
			t.Fatalf("buffered list = %v, want [7, 8]", got)
		}
		// Capacity grows 1 -> 2. Both backing arrays coexist during copy,
		// then each logical item slot is charged separately.
		if consumed := context.BytesConsumed(); consumed != valueSize*5 {
			t.Fatalf("bytes consumed = %d, want %d", consumed, valueSize*5)
		}
	})

	t.Run("reject logical slot after third backing allocation", func(t *testing.T) {
		context := NewEvaluationContextWithLimits(nil, 10, valueSize*9)
		_, err := listBufferValue(ListValue(NumberFromInt64(7), NumberFromInt64(8), NumberFromInt64(9)), context)
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("List.Buffer error = %v, want byte-limit error", err)
		}
		// The third backing array (capacity four) is allocated and charged
		// before the third logical slot is reserved. On failure, all three
		// backing allocations and the first two published slots remain live
		// and accounted; the third logical slot must not be appended.
		if consumed, want := context.BytesConsumed(), valueSize*9; consumed != want {
			t.Fatalf("bytes consumed = %d, want %d (1+2+4 backing slots plus 2 logical slots)", consumed, want)
		}
	})

	t.Run("multiple backing growth steps", func(t *testing.T) {
		context := NewEvaluationContextWithLimits(nil, 10, valueSize*10)
		got, err := listBufferValue(ListValue(NumberFromInt64(7), NumberFromInt64(8), NumberFromInt64(9)), context)
		if err != nil {
			t.Fatalf("List.Buffer: %v", err)
		}
		items, ok := got.List()
		if !ok || len(items) != 3 || items[0].String() != "7" || items[1].String() != "8" || items[2].String() != "9" {
			t.Fatalf("buffered list = %v, want [7, 8, 9]", got)
		}
		if gotCapacity := cap(got.list); gotCapacity != 4 {
			t.Fatalf("buffered list capacity = %d, want geometric capacity 4", gotCapacity)
		}
		// Growth allocates capacities 1 + 2 + 4 while each of the three
		// published logical slots is charged separately.
		if consumed, want := context.BytesConsumed(), valueSize*10; consumed != want {
			t.Fatalf("bytes consumed = %d, want %d (1+2+4 backing slots plus 3 logical slots)", consumed, want)
		}
	})
}
