package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestListWithContextBudgetsMaterializedBackingArrayGrowth(t *testing.T) {
	list := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	valueBytes := int64(unsafe.Sizeof(Value{}))
	// The shared growth policy allocates capacities 1, 2, then 4. Each
	// replacement is charged in full while the previous array is still live.
	wantBytes := valueBytes * (1 + 2 + 4)

	limited := NewEvaluationContextWithLimits(nil, 10, wantBytes-1)
	if _, err := list.ListWithContext(limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("ListWithContext error = %v, want byte-limit error", err)
	}
	if got := limited.BytesConsumed(); got != valueBytes*3 {
		t.Fatalf("bytes consumed before rejected growth = %d, want %d", got, valueBytes*3)
	}

	exact := NewEvaluationContextWithLimits(nil, 10, wantBytes)
	got, err := list.ListWithContext(exact)
	if err != nil {
		t.Fatalf("ListWithContext with exact growth budget: %v", err)
	}
	if len(got) != 3 || got[0].String() != "1" || got[2].String() != "3" {
		t.Fatalf("materialized list = %v, want {1, 2, 3}", got)
	}
	if consumed := exact.BytesConsumed(); consumed != wantBytes {
		t.Fatalf("bytes consumed = %d, want %d", consumed, wantBytes)
	}
}

func TestListWithContextEmptyListDoesNotAllocateOutputSlice(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 0)
	got, err := ListValue().ListWithContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("materialized empty list length = %d, want 0", len(got))
	}
	if consumed := ctx.BytesConsumed(); consumed != 0 {
		t.Fatalf("empty materialization charged %d bytes, want 0", consumed)
	}
}


func TestListGeneratorBudgetsCacheGrowthAndRetriesWithoutReproducingValue(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	valueBytes := int64(unsafe.Sizeof(Value{}))

	firstContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	first, err := list.ListItem(firstContext, 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first generated item = %v, %v; want 1", first, err)
	}
	if got := firstContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("first cache growth charged %d bytes, want %d", got, valueBytes)
	}

	// The second producer callback succeeds, but the capacity-2 replacement
	// cannot be admitted by the exhausted context. The value must be retained.
	if _, err := list.ListItem(firstContext, 1); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second generated item error = %v, want byte-limit error", err)
	}
	if calls != 2 {
		t.Fatalf("producer calls after cache admission failure = %d, want 2", calls)
	}
	if got := firstContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("bytes after rejected cache growth = %d, want %d", got, valueBytes)
	}

	// A fresh evaluation admits the pending value. The producer must not run
	// again, because its successful result was already committed.
	retryContext := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	second, err := list.ListItem(retryContext, 1)
	if err != nil || second.String() != "2" {
		t.Fatalf("retried generated item = %v, %v; want 2", second, err)
	}
	if calls != 2 {
		t.Fatalf("producer calls after cache retry = %d, want 2", calls)
	}
	if got := retryContext.BytesConsumed(); got != 2*valueBytes {
		t.Fatalf("retry cache growth charged %d bytes, want %d", got, 2*valueBytes)
	}
}
