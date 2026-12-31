package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableFromListDynamicSourceStopsAtRowBudgetWithoutPublishingTable(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 2, 1<<20)
	_, err := evalBudgetedM(t,
		`Table.FromList(List.Generate(() => 1, each _ <= 3, each _ + 1))`, ctx)
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("error = %v, want row budget error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 before table allocation", got)
	}
}

func TestTableFromListHonorsHostCancellationBeforeConversion(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithLimits(host, 100, 1<<20)

	_, err := evalBudgetedM(t, `Table.FromList({"a,b", "c,d"})`, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after pre-cancellation", got)
	}
}

func TestEmptyTableConstructorsHonorHostCancellation(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{name: "FromList", source: `Table.FromList({})`},
		{name: "FromRows", source: `Table.FromRows({})`},
		{name: "FromColumns", source: `Table.FromColumns({})`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			cancel()
			ctx := NewEvaluationContextWithLimits(host, 100, 1<<20)
			_, err := evalBudgetedM(t, test.source, ctx)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("bytes consumed = %d, want 0 after pre-cancellation", got)
			}
		})
	}
}
