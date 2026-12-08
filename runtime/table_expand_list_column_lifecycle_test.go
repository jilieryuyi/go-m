package runtime

import (
	"errors"
	"testing"
)

type expandListLifecycleIterator struct {
	readErr error
	closeErr error
	calls int
	closed int
}

func (it *expandListLifecycleIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.readErr != nil { return Value{}, false, it.readErr }
	return Value{}, false, nil
}

func (it *expandListLifecycleIterator) Close() error {
	it.closed++
	return it.closeErr
}

func TestExpandListColumnReplaysExplicitCloseFailure(t *testing.T) {
	closeErr := errors.New("expand-list source close failed")
	inner := &expandListLifecycleIterator{closeErr: closeErr}
	it := &expandListColumnIterator{inner: inner}
	if err := it.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close() = %v, want source close error", err)
	}
	for i := 0; i < 2; i++ {
		if _, ok, err := it.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
			t.Fatalf("Next after Close #%d = (ok=%v, err=%v), want replayed close error", i+1, ok, err)
		}
	}
	if err := it.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("repeated Close() = %v, want replayed close error", err)
	}
	if inner.closed != 1 { t.Fatalf("source close count=%d, want 1", inner.closed) }
}

func TestExpandListColumnReturnsCloseFailureAtEOF(t *testing.T) {
	closeErr := errors.New("expand-list EOF close failed")
	inner := &expandListLifecycleIterator{closeErr: closeErr}
	it := &expandListColumnIterator{inner: inner}
	for i := 0; i < 2; i++ {
		if _, ok, err := it.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
			t.Fatalf("Next at EOF #%d = (ok=%v, err=%v), want close error", i+1, ok, err)
		}
	}
	if inner.closed != 1 { t.Fatalf("source close count=%d, want 1", inner.closed) }
}

func TestExpandListColumnAggregatesReadAndCloseFailures(t *testing.T) {
	readErr := errors.New("expand-list source read failed")
	closeErr := errors.New("expand-list source close failed")
	inner := &expandListLifecycleIterator{readErr: readErr, closeErr: closeErr}
	it := &expandListColumnIterator{inner: inner}
	for i := 0; i < 2; i++ {
		_, ok, err := it.Next(NewEvaluationContext())
		if ok || !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want both terminal causes", i+1, ok, err)
		}
	}
	if inner.closed != 1 { t.Fatalf("source close count=%d, want 1", inner.closed) }
}

func TestExpandListColumnDoesNotCloseOnTransientReadFailure(t *testing.T) {
	inner := &expandListLifecycleIterator{readErr: ErrEvaluationByteLimit}
	it := &expandListColumnIterator{inner: inner}
	if _, ok, err := it.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("transient Next = (ok=%v, err=%v)", ok, err)
	}
	if inner.closed != 0 { t.Fatalf("source closed after transient error: %d", inner.closed) }
}


func TestExpandListColumnCloseReleasesActiveListCursor(t *testing.T) {
	list := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	listIterator, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	row, err := RecordValue(RecordField{Name: "items", Value: list})
	if err != nil {
		t.Fatal(err)
	}
	iterator := &expandListColumnIterator{
		inner: &expandListLifecycleIterator{},
		column: "items",
		outerColumnCount: 1,
		pendingRow: row,
		hasPendingRow: true,
		listInitialized: true,
		items: listIterator,
		hasPendingItem: true,
		pendingItem: NumberFromInt64(1),
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if !listIterator.closed {
		t.Fatal("active list cursor was not closed when expansion was closed early")
	}
	if listIterator.list.IsValid() || listIterator.context != nil {
		t.Fatal("closed list cursor retained its source list or construction context")
	}
	if iterator.items != nil || iterator.hasPendingItem || iterator.pendingItem.IsValid() ||
		iterator.hasPendingRow || iterator.pendingRow.IsValid() {
		t.Fatal("ExpandListColumn retained pending list or row state after Close")
	}
}
