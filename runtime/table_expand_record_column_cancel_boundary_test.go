package runtime

import (
	"context"
	"errors"
	"testing"
)

type expandRecordCountingRowIterator struct {
	row        Value
	calls      int
	closeCalls int
	delivered  bool
}

func (it *expandRecordCountingRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	return it.row, true, nil
}

func (it *expandRecordCountingRowIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *expandRecordCountingRowIterator) tableIteratorCleanupPending() bool { return false }

type expandRecordCancelOnYieldIterator struct {
	row       Value
	cancel    context.CancelFunc
	calls     int
	closed    int
	delivered bool
}

func (it *expandRecordCancelOnYieldIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	it.cancel()
	return it.row, true, nil
}

func (it *expandRecordCancelOnYieldIterator) Close() error {
	it.closed++
	return nil
}

func (it *expandRecordCancelOnYieldIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandRecordColumnRetainsSourceRowWhenReadCancelsConsumer(t *testing.T) {
	nested := mustRecord(t, RecordField{Name: "name", Value: TextValue("record-retained")})
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(41)},
		RecordField{Name: "payload", Value: nested},
	)
	host, cancel := context.WithCancel(context.Background())
	sourceIterator := &expandRecordCancelOnYieldIterator{row: outerRow, cancel: cancel}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	expandedValue, err := tableExpandRecordColumn([]Value{
		TableValue(source),
		TextValue("payload"),
		ListValue(TextValue("name")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, ok := expandedValue.Table()
	if !ok {
		t.Fatal("ExpandRecordColumn did not return a table")
	}
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close ExpandRecordColumn source-cancellation iterator: %v", closeErr)
		}
	})

	cancelledContext := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(cancelledContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if sourceIterator.calls != 1 {
		t.Fatalf("source calls after cancellation=%d, want 1", sourceIterator.calls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want row", ok, err)
	}
	name, found, err := row.FieldWithContext("name", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded name found=%v err=%v", found, err)
	}
	if got, _ := name.Text(); got != "record-retained" {
		t.Fatalf("expanded name=%q, want record-retained", got)
	}
	if sourceIterator.calls != 1 {
		t.Fatalf("source calls after resume=%d, want 1", sourceIterator.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if sourceIterator.closed != 1 {
		t.Fatalf("source close calls=%d, want 1", sourceIterator.closed)
	}
}

func TestExpandRecordColumnStopsFieldEvaluationWhenConsumerCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	firstCalls, secondCalls := 0, 0
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			cancel()
			return TextValue("first-value"), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			return TextValue("second-value"), nil
		})},
	})
	outerRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(8), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return nested, nil
		})},
	})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return &p8194SingleRowIterator{row: outerRow}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("payload"),
		ListValue(TextValue("first"), TextValue("second")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := value.Table()
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close ExpandRecordColumn field-cancellation iterator: %v", closeErr)
		}
	})

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if firstCalls != 1 || secondCalls != 0 {
		t.Fatalf("field calls after cancellation first=%d second=%d; want 1/0", firstCalls, secondCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want expanded row", ok, err)
	}
	for name, want := range map[string]string{"first": "first-value", "second": "second-value"} {
		got, found, fieldErr := row.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found {
			t.Fatalf("field %q found=%v err=%v", name, found, fieldErr)
		}
		if text, _ := got.Text(); text != want {
			t.Fatalf("field %q=%q, want %q", name, text, want)
		}
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("field calls after resume first=%d second=%d; want 1/1", firstCalls, secondCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}
