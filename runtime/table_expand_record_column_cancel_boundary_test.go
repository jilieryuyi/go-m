package runtime

import (
	"context"
	"errors"
	"testing"
)

type expandRecordCancelOnYieldIterator struct {
	row Value
	cancel context.CancelFunc
	calls int
	closed int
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
