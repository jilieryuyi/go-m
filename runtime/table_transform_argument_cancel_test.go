package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTransformColumnsObservesCancellationBeforeOperationListInspection(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "amount", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "amount"}}, []Value{row})
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithContext(host)
	operations := ListValue(ListValue(TextValue("amount"), NumberValueFromInt64(0)))

	_, err = tableTransformColumns([]Value{TableValue(table), operations}, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("TransformColumns error = %v, want context.Canceled", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 before argument inspection", got)
	}
}

func TestTransformColumnTypesObservesCancellationBeforeOperationListInspection(t *testing.T) {
	table, operations := transformColumnTypesBudgetFixture(t)
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithContext(host)

	_, err := tableTransformColumnTypes([]Value{table, operations}, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("TransformColumnTypes error = %v, want context.Canceled", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 before argument inspection", got)
	}
}
