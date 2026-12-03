package runtime

import (
	"errors"
	"testing"
)

type trackedBufferTableIterator struct {
	rows []Value
	index int
	closed int
}

func (it *trackedBufferTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context != nil {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *trackedBufferTableIterator) Close() error {
	it.closed++
	return nil
}

func TestTableBufferCreatesIndependentRepeatableSnapshot(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	opens := 0
	var sourceIterator *trackedBufferTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		sourceIterator = &trackedBufferTableIterator{rows: rows}
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	buffered, err := source.Buffer(NewEvaluationContext())
	if err != nil {
		t.Fatalf("Buffer: %v", err)
	}
	if opens != 1 {
		t.Fatalf("source opened %d times, want once", opens)
	}
	if sourceIterator.closed != 1 {
		t.Fatalf("source iterator closed %d times, want once", sourceIterator.closed)
	}
	if buffered.iteratorFactory != nil || len(buffered.rows) != 2 {
		t.Fatalf("buffer did not produce eager snapshot: factory=%t rows=%d", buffered.iteratorFactory != nil, len(buffered.rows))
	}
	if got := buffered.Plan().Operation; got != "Materialized" {
		t.Fatalf("buffer plan operation = %q, want Materialized", got)
	}

	for pass := 0; pass < 2; pass++ {
		count, countErr := buffered.CountRows(NewEvaluationContext())
		if countErr != nil || count != 2 {
			t.Fatalf("buffer pass %d count=%d err=%v, want 2", pass, count, countErr)
		}
	}
	if opens != 1 {
		t.Fatalf("reading buffer reopened source %d times, want one total open", opens)
	}
}

func TestTableBufferIsShallowForNestedLazyValues(t *testing.T) {
	nestedCalls := 0
	nested := Value{kind: KindList, lazyList: []*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
		nestedCalls++
		return NumberFromInt64(42), nil
	})}}
	row, err := RecordValue(RecordField{Name: "payload", Value: nested})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewLazyTable([]TableColumn{{Name: "payload"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	buffered, err := source.Buffer(NewEvaluationContext())
	if err != nil {
		t.Fatalf("Buffer: %v", err)
	}
	if nestedCalls != 0 {
		t.Fatalf("Buffer forced nested list %d times, want shallow outer-row buffering", nestedCalls)
	}
	bufferedRow := buffered.rows[0]
	payload, exists := bufferedRow.Field("payload")
	if !exists || payload.Kind() != KindList {
		t.Fatalf("buffered nested payload = %v, exists=%t; want list", payload.Kind(), exists)
	}
	value, err := payload.ListItem(NewEvaluationContext(), 0)
	if err != nil || value.String() != "42" {
		t.Fatalf("nested value = %s err=%v, want 42", value.String(), err)
	}
	if nestedCalls != 1 {
		t.Fatalf("nested thunk calls = %d, want exactly one after explicit access", nestedCalls)
	}
}

func TestTableBufferBudgetFailureClosesIteratorAndCanRetry(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	opens := 0
	iterators := make([]*trackedBufferTableIterator, 0, 2)
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		iterator := &trackedBufferTableIterator{rows: rows}
		iterators = append(iterators, iterator)
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	limited := NewEvaluationContextWithLimits(nil, 10, 128)
	if _, err := source.Buffer(limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Buffer error = %v, want byte budget error", err)
	}
	if opens != 1 || iterators[0].closed != 1 {
		t.Fatalf("failed buffer opens=%d close_count=%d, want 1 and 1", opens, iterators[0].closed)
	}

	buffered, err := source.Buffer(NewEvaluationContext())
	if err != nil {
		t.Fatalf("retry Buffer: %v", err)
	}
	if opens != 2 || iterators[1].closed != 1 {
		t.Fatalf("retry opens=%d close_count=%d, want 2 and 1", opens, iterators[1].closed)
	}
	if len(buffered.rows) != 2 {
		t.Fatalf("retry buffered rows=%d, want 2", len(buffered.rows))
	}
}
