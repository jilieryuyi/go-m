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

	// Cancel from inside the source Next callback, after it has acquired the
	// row but before the validating iterator publishes it. This makes the
	// test independent of the number of context checks in wrapper layers.
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	source.cancel = cancel
	limited := NewEvaluationContextWithLimits(host, 1, 1<<20)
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

type p10889RowBudgetSource struct {
	row Value
	nextCalls int
	closeCalls int
	cancel context.CancelFunc
}

func (it *p10889RowBudgetSource) Next(context *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		// Model an upstream iterator stage consuming the caller's only row
		// allowance. The enclosing validating iterator will then fail its own
		// publication charge; cancellation must win that race.
		if err := context.consumeRows(1); err != nil {
			return Value{}, false, err
		}
		if it.cancel != nil {
			it.cancel()
		}
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p10889RowBudgetSource) Close() error {
	it.closeCalls++
	return nil
}

func (it *p10889RowBudgetSource) tableIteratorCleanupPending() bool { return false }
