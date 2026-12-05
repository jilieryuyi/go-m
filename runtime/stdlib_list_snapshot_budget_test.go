package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestSnapshotDistinctValueChargesListBackingStorage(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 48)
	source := ListValue(NumberFromInt64(1))
	snapshot, err := snapshotDistinctValue(source, ctx)
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if got := snapshot.String(); got != "{1}" {
		t.Fatalf("snapshot = %s, want {1}", got)
	}
	if got := ctx.BytesConsumed(); got != 48 {
		t.Fatalf("bytes consumed = %d, want 48", got)
	}
}

func TestSnapshotDistinctValueChargesNestedListBackingStorage(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 96)
	source := ListValue(ListValue(NumberFromInt64(1)))
	snapshot, err := snapshotDistinctValue(source, ctx)
	if err != nil {
		t.Fatalf("nested snapshot failed: %v", err)
	}
	if got := snapshot.String(); got != "{{1}}" {
		t.Fatalf("snapshot = %s, want {{1}}", got)
	}
	if got := ctx.BytesConsumed(); got != 96 {
		t.Fatalf("bytes consumed = %d, want 96", got)
	}
}

func TestSnapshotDistinctValueChargesRecordFieldsAndNames(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 113)
	source, err := RecordValue(RecordField{Name: "a", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := snapshotDistinctValue(source, ctx)
	if err != nil {
		t.Fatalf("record snapshot failed: %v", err)
	}
	if got := snapshot.String(); got != "[a = 1]" {
		t.Fatalf("snapshot = %s, want [a = 1]", got)
	}
	if got := ctx.BytesConsumed(); got != 113 {
		t.Fatalf("bytes consumed = %d, want 113", got)
	}
}

func TestSnapshotDistinctValueRejectsOverBudgetBeforeAppending(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 47)
	_, err := snapshotDistinctValue(ListValue(NumberFromInt64(1)), ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("snapshot error = %v, want byte-limit error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected slot = %d, want 0", got)
	}
}

func TestSnapshotDistinctValueRejectsExcessiveNesting(t *testing.T) {
	value := NumberFromInt64(1)
	for i := 0; i <= maxDistinctSnapshotDepth; i++ {
		value = ListValue(value)
	}
	_, err := snapshotDistinctValue(value, NewEvaluationContext())
	if err == nil {
		t.Fatal("expected maximum nesting depth error")
	}
}


func TestDistinctSnapshotStateResumesAfterItemSlotBudgetFailure(t *testing.T) {
	source := ListValue(NumberFromInt64(1), NumberFromInt64(2))
	state := newDistinctSnapshotState(source)

	firstContext := NewEvaluationContextWithLimits(nil, 100, 48)
	if _, err := state.snapshot(firstContext); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first snapshot error = %v, want byte-limit error", err)
	}
	if got := firstContext.BytesConsumed(); got != 48 {
		t.Fatalf("first context consumed %d bytes, want 48", got)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 48)
	result, err := state.snapshot(retryContext)
	if err != nil {
		t.Fatalf("resumed snapshot failed: %v", err)
	}
	if got := result.String(); got != "{1, 2}" {
		t.Fatalf("resumed snapshot = %s, want {1, 2}", got)
	}
	if got := retryContext.BytesConsumed(); got != 48 {
		t.Fatalf("retry context consumed %d bytes, want only the remaining 48", got)
	}
}

func TestDistinctSnapshotStateResumesNestedSnapshotWithoutRechargingPrefix(t *testing.T) {
	source := ListValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(2)),
	)
	state := newDistinctSnapshotState(source)

	firstContext := NewEvaluationContextWithLimits(nil, 100, 144)
	if _, err := state.snapshot(firstContext); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first snapshot error = %v, want byte-limit error", err)
	}
	if got := firstContext.BytesConsumed(); got != 144 {
		t.Fatalf("first context consumed %d bytes, want 144", got)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 48)
	result, err := state.snapshot(retryContext)
	if err != nil {
		t.Fatalf("resumed nested snapshot failed: %v", err)
	}
	if got := result.String(); got != "{{1}, {2}}" {
		t.Fatalf("resumed snapshot = %s, want {{1}, {2}}", got)
	}
	if got := retryContext.BytesConsumed(); got != 48 {
		t.Fatalf("retry context consumed %d bytes, want only the unfinished nested item", got)
	}
}


func TestDistinctSnapshotStateResumesLazyRecordAfterCancellation(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	source := lazyRecordValue([]LazyRecordField{{
		Name: "value",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(7), nil
		}),
	}})
	state := newDistinctSnapshotState(source)

	firstContext := NewEvaluationContextWithContext(canceled)
	if _, err := state.snapshot(firstContext); !errors.Is(err, context.Canceled) {
		t.Fatalf("first record snapshot error = %v, want context.Canceled", err)
	}
	if got := firstContext.BytesConsumed(); got != 117 {
		t.Fatalf("first context consumed %d bytes, want 117", got)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 1)
	result, err := state.snapshot(retryContext)
	if err != nil {
		t.Fatalf("resumed lazy record snapshot failed: %v", err)
	}
	if got := result.String(); got != "[value = 7]" {
		t.Fatalf("resumed record snapshot = %s, want [value = 7]", got)
	}
	if got := retryContext.BytesConsumed(); got != 0 {
		t.Fatalf("retry context consumed %d bytes, want 0 because field storage was already reserved", got)
	}
}
