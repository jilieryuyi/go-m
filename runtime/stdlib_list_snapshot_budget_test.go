package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestSnapshotDistinctValueChargesListBackingStorage(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 24)
	source := ListValue(NumberFromInt64(1))
	snapshot, err := snapshotDistinctValue(source, ctx)
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if got := snapshot.String(); got != "{1}" {
		t.Fatalf("snapshot = %s, want {1}", got)
	}
	if got := ctx.BytesConsumed(); got != 24 {
		t.Fatalf("bytes consumed = %d, want 24", got)
	}
}

func TestSnapshotDistinctValueChargesNestedListBackingStorage(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 48)
	source := ListValue(ListValue(NumberFromInt64(1)))
	snapshot, err := snapshotDistinctValue(source, ctx)
	if err != nil {
		t.Fatalf("nested snapshot failed: %v", err)
	}
	if got := snapshot.String(); got != "{{1}}" {
		t.Fatalf("snapshot = %s, want {{1}}", got)
	}
	if got := ctx.BytesConsumed(); got != 48 {
		t.Fatalf("bytes consumed = %d, want 48", got)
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
	ctx := NewEvaluationContextWithLimits(nil, 100, 23)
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

	firstContext := NewEvaluationContextWithLimits(nil, 100, 24)
	if _, err := state.snapshot(firstContext); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first snapshot error = %v, want byte-limit error", err)
	}
	if got := firstContext.BytesConsumed(); got != 24 {
		t.Fatalf("first context consumed %d bytes, want 24", got)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 24)
	result, err := state.snapshot(retryContext)
	if err != nil {
		t.Fatalf("resumed snapshot failed: %v", err)
	}
	if got := result.String(); got != "{1, 2}" {
		t.Fatalf("resumed snapshot = %s, want {1, 2}", got)
	}
	if got := retryContext.BytesConsumed(); got != 24 {
		t.Fatalf("retry context consumed %d bytes, want only the remaining 24", got)
	}
}

func TestDistinctSnapshotStateResumesNestedSnapshotWithoutRechargingPrefix(t *testing.T) {
	source := ListValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(2)),
	)
	state := newDistinctSnapshotState(source)

	firstContext := NewEvaluationContextWithLimits(nil, 100, 72)
	if _, err := state.snapshot(firstContext); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first snapshot error = %v, want byte-limit error", err)
	}
	if got := firstContext.BytesConsumed(); got != 72 {
		t.Fatalf("first context consumed %d bytes, want 72", got)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 24)
	result, err := state.snapshot(retryContext)
	if err != nil {
		t.Fatalf("resumed nested snapshot failed: %v", err)
	}
	if got := result.String(); got != "{{1}, {2}}" {
		t.Fatalf("resumed snapshot = %s, want {{1}, {2}}", got)
	}
	if got := retryContext.BytesConsumed(); got != 24 {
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

func TestDistinctSnapshotAbortReleasesNestedIteratorAndPartialState(t *testing.T) {
	terminal := errors.New("nested snapshot source failed permanently")
	nested := &listGeneratorData{}
	nested.next = func(*EvaluationContext, int64) (Value, bool, error) {
		return Value{}, false, terminal
	}
	state := newDistinctSnapshotState(ListValue(Value{kind: KindList, listGenerator: nested}))
	if _, err := state.snapshot(NewEvaluationContext()); !errors.Is(err, terminal) {
		t.Fatalf("snapshot error = %v, want nested source failure", err)
	}
	if state.listIterator == nil || state.listChild == nil || state.listChild.listIterator == nil {
		t.Fatal("expected partially retained parent and child iterators before abort")
	}

	state.abort()
	if state.listIterator != nil || state.listChild != nil || state.recordChild != nil {
		t.Fatal("abort retained nested iterator state")
	}
	if state.value.Kind() != KindInvalid || state.listItems != nil || state.result.Kind() != KindInvalid {
		t.Fatal("abort retained source or partial snapshot values")
	}
}
