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

func (it *expandListCancelBoundarySource) tableIteratorCleanupPending() bool { return false }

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
	if !iterator.hasPendingRow {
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

func TestExpandListColumnRetainsRowWhenLazyListFieldEvaluationCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(5), nil
		})},
		{Name: "items", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				cancel()
			}
			return ListValue(TextValue("resumed-item")), nil
		})},
	})
	source := &p8194SingleRowIterator{row: row}
	iterator := &expandListColumnIterator{
		inner: source, column: "items", outerColumnCount: 2,
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if !iterator.hasPendingRow || iterator.listInitialized || !iterator.hasPendingListValue {
		t.Fatalf("pending row=%v list initialized=%v pending field value=%v; want retained row, committed field result, and deferred list initialization",
			iterator.hasPendingRow, iterator.listInitialized, iterator.hasPendingListValue)
	}
	if fieldCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("field calls=%d source Next calls=%d; want exactly 1 each", fieldCalls, source.nextCalls)
	}

	expanded, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want expanded row", ok, err)
	}
	item, found, err := expanded.FieldWithContext("items", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded item found=%v err=%v", found, err)
	}
	if got, _ := item.Text(); got != "resumed-item" {
		t.Fatalf("expanded item=%q, want resumed-item", got)
	}
	if fieldCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after resume field calls=%d source Next calls=%d; want exactly 1 each", fieldCalls, source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source close calls=%d, want 1", source.closeCalls)
	}
}

func TestExpandListColumnCloseAfterSourceCancellationReleasesPendingRow(t *testing.T) {
	row, err := RecordValue(RecordField{
		Name:  "items",
		Value: ListValue(NumberFromInt64(1), NumberFromInt64(2)),
	})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	source := &expandListCancelBoundarySource{row: row, cancel: cancel}
	iterator := &expandListColumnIterator{
		inner:            source,
		column:           "items",
		outerColumnCount: 1,
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if !iterator.hasPendingRow || !iterator.pendingRow.IsValid() {
		t.Fatal("source row was not retained at cancellation boundary")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("first Close = %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close = %v", err)
	}
	if !iterator.closed || iterator.hasPendingRow || iterator.pendingRow.IsValid() ||
		iterator.items != nil || iterator.hasPendingItem || iterator.pendingItem.IsValid() {
		t.Fatal("Close retained pending row, list iterator, or item state")
	}
	if source.closed != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", source.closed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after explicit Close = (ok=%v, err=%v), want clean closed iterator", ok, err)
	}
}
