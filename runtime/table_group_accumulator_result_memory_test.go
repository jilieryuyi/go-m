package runtime

import (
	"testing"
)

type resultShrinkingAccumulator struct {
	retained int64
	firstResultBudget *int64
	observedLaterBudget *int64
}

func (a *resultShrinkingAccumulator) Add(Value, *EvaluationContext) error { return nil }

func (a *resultShrinkingAccumulator) Result(ctx *EvaluationContext) (Value, error) {
	if a.firstResultBudget != nil {
		*a.firstResultBudget = ctx.BytesConsumed()
		a.retained = 0
		a.firstResultBudget = nil
	} else if a.observedLaterBudget != nil {
		*a.observedLaterBudget = ctx.BytesConsumed()
	}
	return NumberFromInt64(1), nil
}

func (a *resultShrinkingAccumulator) RetainedBytes() int64 { return a.retained }

func TestGroupIncrementalRefundsAccumulatorMemoryAfterResult(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("second")}),
	})
	if err != nil {
		t.Fatal(err)
	}

	var firstResultBudget, laterResultBudget int64
	factories := 0
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "value",
		InitialRetainedBytes: 32,
		NewAccumulator: func() TableAccumulator {
			factories++
			acc := &resultShrinkingAccumulator{retained: 32}
			if factories == 1 {
				acc.firstResultBudget = &firstResultBudget
			} else {
				acc.observedLaterBudget = &laterResultBudget
			}
			return acc
		},
	}}, GroupKindLocal)
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 2 {
		t.Fatalf("result rows=%d, want 2", result.RowCount())
	}
	if firstResultBudget == 0 {
		t.Fatal("first Result did not observe a non-zero working-set budget")
	}
	if got, want := firstResultBudget-laterResultBudget, int64(32); got != want {
		t.Fatalf("budget refunded between Result calls=%d, want %d (first=%d later=%d)", got, want, firstResultBudget, laterResultBudget)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary GroupIncremental bytes after return=%d, want 0", got)
	}
}
