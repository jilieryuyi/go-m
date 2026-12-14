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

func (it *trackedBufferTableIterator) tableIteratorCleanupPending() bool { return false }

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

	limited := NewEvaluationContextWithLimits(nil, 10, 100)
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


func TestTableBufferDoesNotMaterializeNestedGeneratedLists(t *testing.T) {
	generated := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated++
		if index >= 2 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 10), true, nil
	}
	nested := Value{kind: KindList, listGenerator: generator}
	row, err := RecordValue(RecordField{Name: "items", Value: nested})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewLazyTable([]TableColumn{{Name: "items"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	buffered, err := source.Buffer(NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.Buffer: %v", err)
	}
	if generated != 0 {
		t.Fatalf("Table.Buffer generated %d nested list values, want zero", generated)
	}
	items, ok := buffered.rows[0].Field("items")
	if !ok || items.Kind() != KindList {
		t.Fatalf("buffered items kind=%v exists=%t, want list", items.Kind(), ok)
	}
	got, err := listBufferValue(items, NewEvaluationContext())
	if err != nil {
		t.Fatalf("nested List.Buffer: %v", err)
	}
	if generated != 3 {
		t.Fatalf("nested generator calls=%d, want two values plus EOF", generated)
	}
	if got.String() != "{10, 11}" {
		t.Fatalf("nested buffered list=%s, want {10, 11}", got.String())
	}
}

func TestListBufferKeepsNestedTableLazyUntilTableBuffer(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outer := ListValue(TableValue(source))
	bufferedOuter, err := listBufferValue(outer, NewEvaluationContext())
	if err != nil {
		t.Fatalf("List.Buffer: %v", err)
	}
	if opens != 0 {
		t.Fatalf("List.Buffer opened nested table %d times, want zero", opens)
	}
	nestedValue, err := bufferedOuter.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	nestedTable, ok := nestedValue.Table()
	if !ok || nestedTable.iteratorFactory == nil {
		t.Fatal("List.Buffer did not preserve the nested lazy table value")
	}
	bufferedTable, err := nestedTable.Buffer(NewEvaluationContext())
	if err != nil {
		t.Fatalf("nested Table.Buffer: %v", err)
	}
	if opens != 1 || len(bufferedTable.rows) != 2 {
		t.Fatalf("nested Table.Buffer opens=%d rows=%d, want 1 and 2", opens, len(bufferedTable.rows))
	}
}


func TestTableBufferKeepsNestedLazyRecordFieldsUnevaluated(t *testing.T) {
	nestedCalls := 0
	nested := Value{
		kind: KindRecord,
		lazyFields: []LazyRecordField{{
			Name: "answer",
			Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				nestedCalls++
				return NumberFromInt64(42), nil
			}),
		}},
		lazyRecordIndex: map[string]int{"answer": 0},
	}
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
		t.Fatalf("Table.Buffer: %v", err)
	}
	if nestedCalls != 0 {
		t.Fatalf("Table.Buffer forced nested record field %d times, want zero", nestedCalls)
	}
	payload, ok := buffered.rows[0].Field("payload")
	if !ok || payload.Kind() != KindRecord {
		t.Fatalf("buffered payload kind=%v exists=%t, want record", payload.Kind(), ok)
	}
	value, exists, err := payload.FieldWithContext("answer", NewEvaluationContext())
	if err != nil || !exists || value.String() != "42" {
		t.Fatalf("nested field value=%s exists=%t err=%v, want 42", value.String(), exists, err)
	}
	if nestedCalls != 1 {
		t.Fatalf("nested field thunk calls=%d, want exactly one after explicit access", nestedCalls)
	}
}


func TestTableBufferDefersNestedLazyRecordErrorsUntilFieldAccess(t *testing.T) {
	fieldErr := errors.New("nested record field failed")
	calls := 0
	nested := lazyRecordValue([]LazyRecordField{{
		Name: "broken",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return Value{}, fieldErr
		}),
	}})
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
		t.Fatalf("Table.Buffer forced a nested field error: %v", err)
	}
	if calls != 0 {
		t.Fatalf("Table.Buffer evaluated failing nested field %d times, want zero", calls)
	}
	payload, ok := buffered.rows[0].Field("payload")
	if !ok || payload.Kind() != KindRecord {
		t.Fatalf("buffered payload kind=%v exists=%t, want record", payload.Kind(), ok)
	}
	_, exists, accessErr := payload.FieldWithContext("broken", NewEvaluationContext())
	if !exists || !errors.Is(accessErr, fieldErr) {
		t.Fatalf("nested field access exists=%t err=%v, want original field error", exists, accessErr)
	}
	if calls != 1 {
		t.Fatalf("failing nested field thunk calls=%d, want exactly one", calls)
	}
	_, _, retryErr := payload.FieldWithContext("broken", NewEvaluationContext())
	if !errors.Is(retryErr, fieldErr) {
		t.Fatalf("repeated nested field access err=%v, want cached original error", retryErr)
	}
	if calls != 1 {
		t.Fatalf("cached failing nested field thunk calls=%d, want one", calls)
	}
}
