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
