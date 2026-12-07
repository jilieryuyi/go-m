package runtime

import (
	"errors"
	"testing"
)

func transformColumnTypesBudgetFixture(t *testing.T) (Value, Value) {
	t.Helper()
	table, err := NewTable([]TableColumn{{Name: "amount"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The operation pair is intentionally malformed: budget admission must
	// happen before the parser reaches its semantic validation.
	operations := ListValue(ListValue(TextValue("amount"), NumberFromInt64(1)))
	return TableValue(table), operations
}

func TestTransformColumnTypesReservesOuterWorkspaceBeforeSnapshot(t *testing.T) {
	table, operations := transformColumnTypesBudgetFixture(t)
	ctx := NewEvaluationContextWithLimits(nil, 10, 159)

	_, err := tableTransformColumnTypes([]Value{table, operations}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumnTypes error = %v, want outer-workspace byte-limit error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 when outer workspace is rejected", got)
	}
}

func TestTransformColumnTypesReservesNestedPairBeforeSnapshot(t *testing.T) {
	table, operations := transformColumnTypesBudgetFixture(t)
	// One operation plus one schema column requires 160 bytes of outer
	// workspace. The outer list snapshot then consumes one Value slot; the
	// remaining budget is deliberately one byte short of the 64-byte
	// two-element pair workspace.
	ctx := NewEvaluationContextWithLimits(nil, 10, 239)

	_, err := tableTransformColumnTypes([]Value{table, operations}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumnTypes error = %v, want nested-pair byte-limit error", err)
	}
	if got := ctx.BytesConsumed(); got == 0 {
		t.Fatal("outer operation snapshot should be admitted before nested pair reservation")
	}
}
