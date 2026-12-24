package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-889: row-budget exhaustion must not become terminal if cancellation
// races with the failed admission. The source row remains pending for retry.
func TestTableTransformRowsCancellationPrecedesRowBudgetFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(889)})
	source := &p10889RowBudgetSource{row: row}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	callbackCalls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "P10889Identity",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			return args[0], nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(table), callback}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	// The demand crosses these host-context checkpoints before the
	// TransformRows cancellation-precedence check after failed row admission:
	// ListItem, generator entry, TransformRows entry, post-open, validating
	// iterator entry, post-source-yield, row normalization, and immediately
	// before the validating iterator's row-budget charge. Cancel at the next
	// check so the source has yielded exactly once and budget failure races
	// with cancellation in TransformRows itself.
	host := &p10889ThresholdContext{Context: context.Background(), cancelAt: 9}
	limited := NewEvaluationContextWithLimits(host, 0, 1<<20)
	if _, err := result.ListItem(limited, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("limited demand error=%v, want context.Canceled", err)
	}
	if source.nextCalls != 1 || source.closeCalls != 0 || callbackCalls != 0 {
		t.Fatalf("after cancellation: Next=%d Close=%d callback=%d, want 1/0/0", source.nextCalls, source.closeCalls, callbackCalls)
	}

	got, err := result.ListItem(NewEvaluationContextWithLimits(nil, 10, 1<<20), 0)
	if err != nil || got.Kind() != KindRecord {
		t.Fatalf("retry item=%v err=%v, want record", got, err)
	}
	if source.nextCalls != 1 || source.closeCalls != 0 || callbackCalls != 1 {
		t.Fatalf("after retry: Next=%d Close=%d callback=%d, want 1/0/1", source.nextCalls, source.closeCalls, callbackCalls)
	}
}

type p10889ThresholdContext struct {
	context.Context
	calls int
	cancelAt int
}

func (c *p10889ThresholdContext) Err() error {
	c.calls++
	if c.calls >= c.cancelAt { return context.Canceled }
	return nil
}

type p10889RowBudgetSource struct {
	row Value
	nextCalls int
	closeCalls int
}

func (it *p10889RowBudgetSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 { return it.row, true, nil }
	return Value{}, false, nil
}

func (it *p10889RowBudgetSource) Close() error {
	it.closeCalls++
	return nil
}

func (it *p10889RowBudgetSource) tableIteratorCleanupPending() bool { return false }
