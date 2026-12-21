package runtime

import (
	"fmt"
	"testing"
)

func TestListIteratorTreatsWrappedDynamicExhaustionAsEOF(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index == 0 {
			return NumberFromInt64(283), true, nil
		}
		return Value{}, false, fmt.Errorf("dynamic source exhausted at index %d: %w", index, ErrListIndexOutOfRange)
	}

	evalContext := NewEvaluationContext()
	iterator, err := NewListIterator(Value{kind: KindList, listGenerator: generator}, evalContext)
	if err != nil {
		t.Fatal(err)
	}

	item, ok, err := iterator.Next()
	if err != nil || !ok || item.String() != "283" {
		t.Fatalf("first Next = (%v, %t, %v), want (283, true, nil)", item, ok, err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		item, ok, err = iterator.Next()
		if err != nil || ok {
			t.Fatalf("exhausted Next %d = (%v, %t, %v), want zero value, false, nil", attempt, item, ok, err)
		}
	}

	if !iterator.exhausted {
		t.Fatal("iterator did not remember dynamic-list exhaustion")
	}
	if remaining := iterator.Remaining(); remaining != 0 {
		t.Fatalf("Remaining() after EOF = %d, want 0", remaining)
	}
	if calls != 2 {
		t.Fatalf("generator calls = %d, want one value and one exhaustion probe", calls)
	}
	if rows := evalContext.RowsConsumed(); rows != 1 {
		t.Fatalf("rows consumed = %d, want one", rows)
	}
}
