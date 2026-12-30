package runtime

import (
	"errors"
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
	// The accumulator working set must be fully refunded, while the
	// caller-visible result table retains its own output budget.
	expected := NewEvaluationContext()
	if _, err := newTableWithContext(result.columns, result.rows, expected); err != nil {
		t.Fatalf("rebuild GroupIncremental output budget: %v", err)
	}
	if got, want := ctx.BytesConsumed(), expected.BytesConsumed(); got != want {
		t.Fatalf("GroupIncremental retained bytes=%d, want output-only budget %d", got, want)
	}
}


type resultGrowingAccumulator struct {
	retained int64
	closed bool
}

func (a *resultGrowingAccumulator) Add(Value, *EvaluationContext) error { return nil }

func (a *resultGrowingAccumulator) Result(*EvaluationContext) (Value, error) {
	a.retained = 2 << 20
	return NumberFromInt64(1), nil
}

func (a *resultGrowingAccumulator) RetainedBytes() int64 { return a.retained }

func (a *resultGrowingAccumulator) Close() error {
	a.closed = true
	return nil
}

func TestGroupIncrementalRejectsAccumulatorMemoryGrowthAfterResult(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("only")}),
	})
	if err != nil {
		t.Fatal(err)
	}

	accumulator := &resultGrowingAccumulator{}
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	result, err := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "value",
		NewAccumulator: func() TableAccumulator { return accumulator },
	}}, GroupKindGlobal)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("GroupIncremental error=%v, want ErrEvaluationByteLimit", err)
	}
	if result != nil {
		t.Fatalf("result=%v, want nil when Result-phase memory growth is rejected", result)
	}
	if !accumulator.closed {
		t.Fatal("accumulator Close was not called after Result-phase budget rejection")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary GroupIncremental bytes after rejected result=%d, want 0", got)
	}
}


type resultGrowingFailingAccumulator struct {
	retained int64
	closed bool
	resultErr error
}

func (a *resultGrowingFailingAccumulator) Add(Value, *EvaluationContext) error { return nil }

func (a *resultGrowingFailingAccumulator) Result(*EvaluationContext) (Value, error) {
	a.retained = 2 << 20
	return Value{}, a.resultErr
}

func (a *resultGrowingFailingAccumulator) RetainedBytes() int64 { return a.retained }

func (a *resultGrowingFailingAccumulator) Close() error {
	a.closed = true
	return nil
}

func TestGroupIncrementalPreservesResultAndBudgetErrors(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("only")}),
	})
	if err != nil {
		t.Fatal(err)
	}

	resultErr := errors.New("accumulator result failed")
	accumulator := &resultGrowingFailingAccumulator{resultErr: resultErr}
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	result, err := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "value",
		NewAccumulator: func() TableAccumulator { return accumulator },
	}}, GroupKindGlobal)
	if !errors.Is(err, resultErr) {
		t.Fatalf("GroupIncremental error=%v, want wrapped Result error", err)
	}
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("GroupIncremental error=%v, want wrapped budget error too", err)
	}
	if result != nil {
		t.Fatalf("result=%v, want nil when Result and budget admission both fail", result)
	}
	if !accumulator.closed {
		t.Fatal("accumulator Close was not called after combined failure")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary GroupIncremental bytes after combined failure=%d, want 0", got)
	}
}
