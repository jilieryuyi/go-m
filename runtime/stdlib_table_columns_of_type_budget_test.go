package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func tableColumnsOfTypeBudgetFixture(t *testing.T) []Value {
	t.Helper()
	table, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "name", TypeName: "text"},
		{Name: "active", TypeName: "logical"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requested := ListValue(
		TypeValue(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}),
		TypeValue(semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}),
	)
	return []Value{TableValue(table), requested}
}

func TestTableColumnsOfTypeReservesExactOutputBeforeAllocation(t *testing.T) {
	args := tableColumnsOfTypeBudgetFixture(t)

	limited := NewEvaluationContextWithLimits(nil, 10, 95)
	if _, err := tableColumnsOfType(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("ColumnsOfType with one-byte-short budget error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 48 {
		t.Fatalf("bytes consumed after rejected output reservation = %d, want 48 for the requested-type snapshot", got)
	}

	admitted := NewEvaluationContextWithLimits(nil, 10, 96)
	result, err := tableColumnsOfType(args, admitted)
	if err != nil {
		t.Fatalf("ColumnsOfType with exact output budget: %v", err)
	}
	items, ok := result.List()
	if !ok || len(items) != 2 || items[0].String() != `"id"` || items[1].String() != `"name"` {
		t.Fatalf("ColumnsOfType result = %v, want [id name]", result)
	}
	if got := admitted.BytesConsumed(); got != 96 {
		t.Fatalf("bytes consumed = %d, want 96 (48-byte requested-type snapshot plus 48-byte output slice)", got)
	}
}

func TestTableColumnsOfTypeObservesCancellationBeforeSchemaScan(t *testing.T) {
	args, _ := tableColumnsOfTypeBudgetFixture(t)
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithLimits(host, 10, 1<<20)

	_, err := tableColumnsOfType(args, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ColumnsOfType error = %v, want context cancellation", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("canceled ColumnsOfType retained %d bytes, want 0", got)
	}
}
