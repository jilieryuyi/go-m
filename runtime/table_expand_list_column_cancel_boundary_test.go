package runtime

import (
	"context"
	"errors"
	"testing"
)

type expandListCancelBoundarySource struct {
	row    Value
	calls  int
	closed int
	cancel context.CancelFunc
}

func (it *expandListCancelBoundarySource) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls != 1 {
		return Value{}, false, nil
	}
	it.cancel()
	return it.row, true, nil
}

func (it *expandListCancelBoundarySource) Close() error {
	it.closed++
	return nil
}

func TestExpandListColumnRetainsSourceRowWhenReadCancelsConsumer(t *testing.T) {
	row, err := RecordValue(RecordField{
		Name:  "items",
		Value: ListValue(NumberFromInt64(10), NumberFromInt64(20)),
	})
	if err != nil {
		t.Fatal(err)
	}

	hostContext, cancel := context.WithCancel(context.Background())
	source := &expandListCancelBoundarySource{row: row, cancel: cancel}
	iterator := &expandListColumnIterator{
		inner:            source,
		column:           "items",
		outerColumnCount: 1,
	}

	cancelledContext := NewEvaluationContextWithLimits(hostContext, 100, 1<<20)
	if _, ok, err := iterator.Next(cancelledContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if source.calls != 1 {
		t.Fatalf("source calls after cancellation = %d, want 1", source.calls)
	}
	if iterator.hasPendingRow != true {
		t.Fatal("source row was not retained after cancellation")
	}

	resumedContext := NewEvaluationContextWithLimits(context.Background(), 100, 1<<20)
	for index, want := range []int64{10, 20} {
		value, ok, err := iterator.Next(resumedContext)
		if err != nil || !ok {
			t.Fatalf("resumed Next #%d = (ok=%v, err=%v)", index+1, ok, err)
		}
		item, found, err := value.FieldWithContext("items", resumedContext)
		if err != nil || !found {
			t.Fatalf("expanded field #%d: found=%v err=%v", index+1, found, err)
		}
		got, valid := item.Number()
		if !valid || got.Num().Int64() != want || !got.IsInt() {
			t.Fatalf("expanded item #%d = %v, want %d", index+1, item, want)
		}
	}
	if source.calls != 1 {
		t.Fatalf("source calls after resume = %d, want 1 (row must not be skipped or reread)", source.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closed != 1 {
		t.Fatalf("source close count = %d, want 1", source.closed)
	}
}
