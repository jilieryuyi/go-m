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


type expandListFailureRowIterator struct {
	row Value
	nextCalls int
	closeCalls int
}

func (it *expandListFailureRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *expandListFailureRowIterator) Close() error {
	it.closeCalls++
	return nil
}

func TestExpandListColumnPermanentItemFailureReleasesPendingCursorAndRow(t *testing.T) {
	itemFailure := errors.New("generated list item failed")
	sourceListGenerator := &listGeneratorData{}
	sourceListGenerator.next = func(*EvaluationContext, int64) (Value, bool, error) {
		return Value{}, false, itemFailure
	}
	row, err := RecordValue(RecordField{
		Name: "items",
		Value: Value{kind: KindList, listGenerator: sourceListGenerator},
	})
	if err != nil {
		t.Fatal(err)
	}
	source := &expandListFailureRowIterator{row: row}
	iterator := &expandListColumnIterator{
		inner: source,
		column: "items",
		outerColumnCount: 1,
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, itemFailure) {
		t.Fatalf("Next() = (ok=%v, err=%v), want permanent list item failure", ok, firstErr)
	}
	if !iterator.closed || iterator.terminalErr == nil {
		t.Fatal("permanent list item failure did not terminate the expansion iterator")
	}
	if iterator.items != nil || iterator.hasPendingRow || iterator.pendingRow.IsValid() ||
		iterator.hasPendingItem || iterator.pendingItem.IsValid() || iterator.listInitialized {
		t.Fatal("terminal expansion retained its active list cursor or pending row/item")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly one", source.closeCalls)
	}
	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	if ok || repeatedErr != iterator.terminalErr || !errors.Is(repeatedErr, itemFailure) {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal failure", ok, repeatedErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("repeated Next retried source Close: calls=%d", source.closeCalls)
	}
}

func TestExpandListColumnTransientItemFailureRetainsCursorForRetry(t *testing.T) {
	transientErr := ErrEvaluationByteLimit
	generatedCalls := 0
	sourceListGenerator := &listGeneratorData{}
	sourceListGenerator.next = func(*EvaluationContext, int64) (Value, bool, error) {
		generatedCalls++
		if generatedCalls == 1 {
			return Value{}, false, transientErr
		}
		return NumberFromInt64(7), true, nil
	}
	row, err := RecordValue(RecordField{
		Name: "items",
		Value: Value{kind: KindList, listGenerator: sourceListGenerator},
	})
	if err != nil {
		t.Fatal(err)
	}
	source := &expandListFailureRowIterator{row: row}
	iterator := &expandListColumnIterator{
		inner: source,
		column: "items",
		outerColumnCount: 1,
	}

	if _, ok, firstErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(firstErr, transientErr) {
		t.Fatalf("first Next() = (ok=%v, err=%v), want transient item failure", ok, firstErr)
	}
	if iterator.closed || iterator.items == nil || iterator.items.closed ||
		!iterator.hasPendingRow || !iterator.pendingRow.IsValid() || !iterator.listInitialized {
		t.Fatal("transient item failure discarded the active cursor or pending source row")
	}
	if source.closeCalls != 0 {
		t.Fatalf("source Close calls after transient failure = %d, want 0", source.closeCalls)
	}

	value, ok, retryErr := iterator.Next(NewEvaluationContext())
	if retryErr != nil || !ok {
		t.Fatalf("retry Next() = (ok=%v, err=%v), want one output row", ok, retryErr)
	}
	item, found, err := value.FieldWithContext("items", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded item lookup = (found=%v, err=%v)", found, err)
	}
	number, isNumber := item.Number()
	if !isNumber || number.RatString() != "7" {
		t.Fatalf("expanded item = %v, want 7", item)
	}
	if generatedCalls != 2 {
		t.Fatalf("list generator calls = %d, want 2 (one failed attempt and one retry)", generatedCalls)
	}
	if iterator.closed || iterator.items == nil || iterator.items.closed {
		t.Fatal("successful retry unexpectedly closed the still-active list cursor")
	}
	if source.closeCalls != 0 {
		t.Fatalf("source Close calls after successful retry = %d, want 0 before EOF/Close", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close() after retry = %v", err)
	}
	if !iterator.closed || iterator.items != nil || source.closeCalls != 1 {
		t.Fatal("explicit Close did not release the retried cursor and source exactly once")
	}
}

