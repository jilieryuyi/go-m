package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestListZipItemBudgetsTupleBeforeReadingSources(t *testing.T) {
	leftCalls, rightCalls := 0, 0
	left := &listGeneratorData{}
	left.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftCalls++
		if index > 0 { return Value{}, false, nil }
		return NumberFromInt64(7), true, nil
	}
	right := &listGeneratorData{}
	right.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		rightCalls++
		if index > 0 { return Value{}, false, nil }
		return NumberFromInt64(9), true, nil
	}
	zipped := Value{kind: KindList, listZip: &listZipData{
		sources: []Value{
			{kind: KindList, listGenerator: left},
			{kind: KindList, listGenerator: right},
		},
		length: 1,
	}}

	valueBytes := int64(unsafe.Sizeof(Value{}))
	// Tuple construction grows capacities 1 then 2, charging each complete
	// replacement backing array while the previous one remains live.
	wantBytes := valueBytes * 3
	limited := NewEvaluationContextWithLimits(nil, 10, wantBytes-1)
	if _, err := zipped.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("List.Zip ListItem error = %v, want byte-limit error", err)
	}
	if got := limited.BytesConsumed(); got != valueBytes {
		t.Fatalf("bytes consumed before rejected tuple growth = %d, want %d", got, valueBytes)
	}
	if leftCalls != 0 || rightCalls != 0 {
		t.Fatalf("source calls after rejected tuple allocation: left=%d right=%d, want 0", leftCalls, rightCalls)
	}

	exact := NewEvaluationContextWithLimits(nil, 10, wantBytes)
	item, err := zipped.ListItem(exact, 0)
	if err != nil {
		t.Fatalf("List.Zip ListItem with exact budget: %v", err)
	}
	if item.String() != "{7, 9}" {
		t.Fatalf("zipped item = %s, want {7, 9}", item.String())
	}
	if got := exact.BytesConsumed(); got != wantBytes {
		t.Fatalf("bytes consumed = %d, want %d", got, wantBytes)
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("source calls after successful tuple: left=%d right=%d, want 1 each", leftCalls, rightCalls)
	}
}

func TestListZipEmptyTupleDoesNotAllocate(t *testing.T) {
	zipped := Value{kind: KindList, listZip: &listZipData{length: 1}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 0)
	item, err := zipped.ListItem(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if item.String() != "{}" {
		t.Fatalf("empty zipped item = %s, want {}", item.String())
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("empty tuple charged %d bytes, want 0", got)
	}
}
