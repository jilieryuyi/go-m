package runtime

import (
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
