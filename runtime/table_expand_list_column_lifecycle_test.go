package runtime

import (
	"context"
	"errors"
	"strings"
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

func (it *expandListLifecycleIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandListCleanupPendingReflectsChildStateNotOwnership(t *testing.T) {
	inner := &expandListLifecycleIterator{}
	iterator := &expandListColumnIterator{inner: inner}
	pending, stateErr := tableIteratorCleanupPendingSafely(iterator)
	if stateErr != nil || pending {
		t.Fatalf("completed child cleanup state = (pending=%t, err=%v), want false/nil", pending, stateErr)
	}
	if iterator.inner != inner {
		t.Fatal("cleanup-state probe detached the retained child")
	}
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

func (it *expandListFailureRowIterator) tableIteratorCleanupPending() bool { return false }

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

func TestExpandListColumnCloseClearsSchemaAndCursorReferences(t *testing.T) {
	list := ListValue(NumberFromInt64(1), NumberFromInt64(2))
	listCursor, err := NewListIterator(list, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	row, err := RecordValue(RecordField{Name: "a deliberately long list column name", Value: list})
	if err != nil { t.Fatal(err) }
	source := &expandListLifecycleIterator{}
	iterator := &expandListColumnIterator{
		inner: source, column: "a deliberately long list column name",
		outerColumnCount: 1, pendingRow: row, hasPendingRow: true,
		listInitialized: true, items: listCursor,
		pendingItem: NumberFromInt64(1), hasPendingItem: true,
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if iterator.inner != nil || iterator.items != nil || iterator.column != "" || iterator.outerColumnCount != 0 {
		t.Fatalf("Close retained source/schema references: inner=%v items=%v column=%q columns=%d",
			iterator.inner != nil, iterator.items != nil, iterator.column, iterator.outerColumnCount)
	}
	if iterator.pendingRow.IsValid() || iterator.pendingItem.IsValid() || iterator.hasPendingRow || iterator.hasPendingItem {
		t.Fatal("Close retained pending row/item values")
	}
	if !listCursor.closed || listCursor.list.IsValid() || listCursor.context != nil {
		t.Fatal("Close did not detach ListIterator source/context")
	}
	if source.closed != 1 { t.Fatalf("source closes=%d, want 1", source.closed) }
}

func TestExpandListColumnIndependentCursorsDoNotInterfere(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"items", Value:ListValue(TextValue("a"), TextValue("b"))}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}, RecordField{Name:"items", Value:ListValue(TextValue("c"))}),
	}
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"items"}}, rows)
	if err != nil { t.Fatal(err) }
	expandedValue, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := expandedValue.Table()
	first, err := expanded.Iterate()
	if err != nil { t.Fatal(err) }
	second, err := expanded.Iterate()
	if err != nil { t.Fatal(err) }

	row, ok, err := first.Next(NewEvaluationContext())
	if err != nil || !ok || row.String() != `[id = 1, items = "a"]` {
		t.Fatalf("first cursor first row = (%v,%v,%v)", row, ok, err)
	}
	row, ok, err = second.Next(NewEvaluationContext())
	if err != nil || !ok || row.String() != `[id = 1, items = "a"]` {
		t.Fatalf("second cursor first row = (%v,%v,%v)", row, ok, err)
	}
	if err := first.Close(); err != nil { t.Fatal(err) }
	for i, want := range []string{`[id = 1, items = "b"]`, `[id = 2, items = "c"]`} {
		row, ok, err = second.Next(NewEvaluationContext())
		if err != nil || !ok || row.String() != want {
			t.Fatalf("second cursor row %d = (%v,%v,%v), want %s", i+2, row, ok, err, want)
		}
	}
	if _, ok, err := second.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("second cursor EOF = (ok=%v, err=%v)", ok, err)
	}
}



func TestExpandListColumnRetainsOutputWhenWorkingSetRefundFails(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			// Run while withValue materializes the output row, after the
			// 48-byte fixed and 96-byte schema working-set reservation exists.
			if !eval.releaseBytes(144) {
				return Value{}, errors.New("could not inject ExpandListColumn refund failure")
			}
			return NumberFromInt64(1), nil
		})},
		{Name: "items", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return ListValue(TextValue("first"), TextValue("second")), nil
		})},
	})
	source := &expandListFailureRowIterator{row: row}
	iterator := &expandListColumnIterator{inner: source, column: "items", outerColumnCount: 2}

	if got, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "working set cleanup") ||
		!errors.Is(err, ErrTableWorkingSetCleanup) || !isTransientEvaluationError(err) {
		t.Fatalf("first Next=(%v,%t,%v), want retryable working-set refund failure", got, ok, err)
	}
	if iterator.workingSet == nil || !iterator.hasPendingOutput || !iterator.hasPendingItem ||
		iterator.itemIndex != 0 || fieldCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after refund failure: owner=%p pendingOutput=%t pendingItem=%t itemIndex=%d fieldCalls=%d sourceCalls=%d",
			iterator.workingSet, iterator.hasPendingOutput, iterator.hasPendingItem, iterator.itemIndex, fieldCalls, source.nextCalls)
	}
	if err := ctx.consumeBytes(144); err != nil {
		t.Fatalf("repair aggregate ledger: %v", err)
	}
	first, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next=(%v,%t,%v), want retained first item", first, ok, err)
	}
	item, found, err := first.FieldWithContext("items", ctx)
	if err != nil || !found || item.String() != "\"first\"" {
		t.Fatalf("recovered item=%v found=%t err=%v, want first", item, found, err)
	}
	if fieldCalls != 1 || iterator.itemIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("after recovery: fieldCalls=%d itemIndex=%d pendingOutput=%t", fieldCalls, iterator.itemIndex, iterator.hasPendingOutput)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after recovered row=%d, want 0", got)
	}
	second, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("second Next=(%v,%t,%v), want second list item", second, ok, err)
	}
	item, found, err = second.FieldWithContext("items", ctx)
	if err != nil || !found || item.String() != "\"second\"" {
		t.Fatalf("second item=%v found=%t err=%v, want second", item, found, err)
	}
	if source.nextCalls != 1 || fieldCalls != 1 {
		t.Fatalf("source calls=%d field evaluations=%d, want 1/1", source.nextCalls, fieldCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after second row=%d, want 0", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestExpandListColumnCloseRetriesWorkingSetRefund(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := newTableWorkingSet(ctx)
	if err := workingSet.Reserve(64); err != nil { t.Fatal(err) }
	if !ctx.releaseBytes(64) { t.Fatal("failed to inject aggregate/token mismatch") }
	iterator := &expandListColumnIterator{workingSet: workingSet}
	if err := iterator.Close(); err == nil || !strings.Contains(err.Error(), "close cleanup") {
		t.Fatalf("first Close=%v, want working-set refund error", err)
	}
	if iterator.workingSet != workingSet || !iterator.tableIteratorCleanupPending() {
		t.Fatal("Close discarded the still-owned working set")
	}
	if err := ctx.consumeBytes(64); err != nil { t.Fatalf("repair aggregate ledger: %v", err) }
	if err := iterator.Close(); err != nil { t.Fatalf("Close after repair: %v", err) }
	if iterator.workingSet != nil || iterator.tableIteratorCleanupPending() || ctx.BytesConsumed() != 0 {
		t.Fatal("retry did not release the working set completely")
	}
}


func TestExpandListWorkingSetCleanupRetriesThroughNestedValidatingIterators(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			// Inject the mismatch only after ExpandListColumn has reserved its
			// output-row working set and validating wrappers have entered Next.
			if fieldCalls == 0 && !eval.releaseBytes(144) {
				return Value{}, errors.New("could not inject nested validating refund failure")
			}
			return NumberFromInt64(1), nil
		})},
		{Name: "items", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return ListValue(TextValue("first"), TextValue("second")), nil
		})},
	})
	source := &expandListFailureRowIterator{row: row}
	expand := &expandListColumnIterator{inner: source, column: "items", outerColumnCount: 2}
	columns := []TableColumn{{Name: "id"}, {Name: "items"}}
	inner := &validatingTableIterator{inner: expand, columns: columns, normalizeRows: false}
	outer := &validatingTableIterator{inner: inner, columns: columns, normalizeRows: false}

	if got, ok, err := outer.Next(ctx); ok || err == nil ||
		!errors.Is(err, ErrTableWorkingSetCleanup) || !isTransientEvaluationError(err) {
		t.Fatalf("first Next=(%v,%t,%v), want retryable cleanup error", got, ok, err)
	}
	if outer.closed || inner.closed || expand.closed || expand.workingSet == nil ||
		!expand.hasPendingOutput || source.nextCalls != 1 || fieldCalls != 1 {
		t.Fatal("nested validating wrappers terminated the pipeline or lost the pending output")
	}

	if err := ctx.consumeBytes(144); err != nil {
		t.Fatalf("repair aggregate ledger: %v", err)
	}
	first, ok, err := outer.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next=(%v,%t,%v), want original first output", first, ok, err)
	}
	item, found, err := first.FieldWithContext("items", ctx)
	if err != nil || !found || item.String() != "\"first\"" {
		t.Fatalf("recovered item=%v found=%t err=%v, want first", item, found, err)
	}
	if source.nextCalls != 1 || fieldCalls != 1 {
		t.Fatalf("source calls=%d field evaluations=%d, want 1/1", source.nextCalls, fieldCalls)
	}

	second, ok, err := outer.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("second Next=(%v,%t,%v), want second list item", second, ok, err)
	}
	item, found, err = second.FieldWithContext("items", ctx)
	if err != nil || !found || item.String() != "\"second\"" {
		t.Fatalf("second item=%v found=%t err=%v, want second", item, found, err)
	}
	if source.nextCalls != 1 || fieldCalls != 1 {
		t.Fatalf("source calls=%d field evaluations=%d after second output, want 1/1", source.nextCalls, fieldCalls)
	}
	if err := outer.Close(); err != nil {
		t.Fatalf("Close=%v", err)
	}
	if outer.tableIteratorCleanupPending() || inner.tableIteratorCleanupPending() ||
		expand.tableIteratorCleanupPending() || ctx.BytesConsumed() != 0 {
		t.Fatal("nested iterator cleanup did not release all owners")
	}
}


func TestValidatingTableIteratorObservesCancellationAfterClose(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	evaluation := NewEvaluationContextWithLimits(hostContext, 10, 1024)
	inner := &expandListLifecycleIterator{}
	iterator := &validatingTableIterator{inner: inner}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if _, ok, err := iterator.Next(evaluation); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next() after Close = (ok=%v, err=%v), want context cancellation", ok, err)
	}
	if inner.closed != 1 {
		t.Fatalf("inner Close calls = %d, want exactly one", inner.closed)
	}
}


func TestFilterTableIteratorsObserveCancellationAfterClose(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	evaluation := NewEvaluationContextWithLimits(hostContext, 10, 1024)

	cases := []struct {
		name string
		newIterator func(TableRowIterator) TableRowIterator
	}{
		{name: "filter", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &filterTableIterator{inner: inner}
		}},
		{name: "fused filter", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: inner}
		}},
		{name: "expand list", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &expandListColumnIterator{inner: inner}
		}},
		{name: "expand table", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &expandTableColumnIterator{outer: inner}
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			inner := &expandListLifecycleIterator{}
			iterator := test.newIterator(inner)
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close() = %v", err)
			}
			if _, ok, err := iterator.Next(evaluation); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("Next() after Close = (ok=%v, err=%v), want context cancellation", ok, err)
			}
			if inner.closed != 1 {
				t.Fatalf("inner Close calls = %d, want exactly one", inner.closed)
			}
		})
	}
}

func TestExpandListColumnClosedNextPrioritizesCloseFailureOverCancellation(t *testing.T) {
	closeErr := errors.New("expand-list explicit close failure")
	inner := &expandListLifecycleIterator{closeErr: closeErr}
	it := &expandListColumnIterator{inner: inner}
	if err := it.Close(); !errors.Is(err, closeErr) { t.Fatalf("Close() = %v, want close failure", err) }

	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithContext(host)
	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, err := it.Next(ctx)
		if ok || !errors.Is(err, closeErr) || errors.Is(err, context.Canceled) {
			t.Fatalf("closed Next #%d = (ok=%v, err=%v), want close failure before cancellation", attempt, ok, err)
		}
	}
	if inner.closed != 1 { t.Fatalf("inner Close calls=%d, want exactly once", inner.closed) }
}

func TestExpandListColumnCleanClosedNextObservesCancellation(t *testing.T) {
	it := &expandListColumnIterator{}
	if err := it.Close(); err != nil { t.Fatalf("Close() = %v, want clean close", err) }
	host, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, err := it.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("closed Next() = (ok=%v, err=%v), want caller cancellation after clean close", ok, err)
	}
}


type expandListOwnedRowRefundFailureIterator struct {
	row Value
	nextCalls int
	releaseCalls int
	closeCalls int
	releaseErr error
}

func (it *expandListOwnedRowRefundFailureIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	return it.nextOwned(ctx)
}

func (it *expandListOwnedRowRefundFailureIterator) nextOwned(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *expandListOwnedRowRefundFailureIterator) releasePublishedRowReservation() error {
	it.releaseCalls++
	if it.releaseCalls == 1 {
		return it.releaseErr
	}
	return nil
}

func (it *expandListOwnedRowRefundFailureIterator) Close() error {
	it.closeCalls++
	return nil
}

func TestExpandListColumnDoesNotAdvanceAfterEmptyListRowRefundFailure(t *testing.T) {
	empty := ListValue()
	row, err := RecordValue(RecordField{Name: "items", Value: empty})
	if err != nil {
		t.Fatal(err)
	}
	refundErr := errors.New("empty-list source row refund failed")
	source := &expandListOwnedRowRefundFailureIterator{row: row, releaseErr: refundErr}
	iterator := &expandListColumnIterator{inner: source, column: "items", outerColumnCount: 1}

	if _, ok, firstErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(firstErr, refundErr) {
		t.Fatalf("first Next() = (ok=%v, err=%v), want row refund failure", ok, firstErr)
	}
	if source.nextCalls != 1 || source.releaseCalls != 1 || iterator.pendingRowOwner != source {
		t.Fatalf("after failed refund: source Next/release=%d/%d, owner retained=%t",
			source.nextCalls, source.releaseCalls, iterator.pendingRowOwner == source)
	}

	if _, ok, retryErr := iterator.Next(NewEvaluationContext()); ok || retryErr != nil {
		t.Fatalf("retry Next() = (ok=%v, err=%v), want clean EOF", ok, retryErr)
	}
	if source.nextCalls != 2 || source.releaseCalls != 2 || iterator.pendingRowOwner != nil {
		t.Fatalf("after retry: source Next/release=%d/%d, owner retained=%t; want 2/2/false",
			source.nextCalls, source.releaseCalls, iterator.pendingRowOwner == source)
	}
}


func TestExpandListColumnCloseRetriesCursorAfterSourceOwnerRefund(t *testing.T) {
	list := ListValue(NumberFromInt64(1), NumberFromInt64(2))
	cursor, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	row, err := RecordValue(RecordField{Name: "items", Value: list})
	if err != nil {
		t.Fatal(err)
	}
	refundErr := errors.New("source owner refund failed during Close")
	source := &expandListOwnedRowRefundFailureIterator{row: row, releaseErr: refundErr}
	iterator := &expandListColumnIterator{
		inner: source,
		column: "items",
		outerColumnCount: 1,
		pendingRow: row,
		pendingRowOwner: source,
		hasPendingRow: true,
		listInitialized: true,
		items: cursor,
	}

	if err := iterator.Close(); !errors.Is(err, refundErr) {
		t.Fatalf("first Close() = %v, want source owner refund failure", err)
	}
	if !cursor.closed || iterator.items != nil {
		t.Fatal("first Close did not close the list cursor independently of owner refund")
	}
	if iterator.pendingRowOwner != source || !iterator.hasPendingRow {
		t.Fatal("first Close discarded source row ownership after refund failure")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close() = %v, want successful owner refund retry", err)
	}
	if iterator.pendingRowOwner != nil || iterator.hasPendingRow || iterator.pendingRow.IsValid() ||
		iterator.items != nil || iterator.listInitialized {
		t.Fatal("second Close retained pending row/list ownership after successful retry")
	}
	if source.releaseCalls != 2 {
		t.Fatalf("source owner release calls = %d, want 2", source.releaseCalls)
	}
}

func TestExpandListColumnRetriesTransientItemFailureWithFreshContext(t *testing.T) {
	generatedCalls := 0
	listData := &listGeneratorData{}
	listData.next = func(*EvaluationContext, int64) (Value, bool, error) {
		generatedCalls++
		if generatedCalls <= 2 {
			return Value{}, false, ErrEvaluationByteLimit
		}
		return TextValue("recovered"), true, nil
	}
	row, err := RecordValue(RecordField{Name: "items", Value: Value{kind: KindList, listGenerator: listData}})
	if err != nil {
		t.Fatal(err)
	}
	source := &expandListOwnedRowRefundFailureIterator{row: row}
	iterator := &expandListColumnIterator{inner: source, column: "items", outerColumnCount: 1}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next() = (ok=%v, err=%v), want transient list item budget failure", ok, err)
	}
	cursor := iterator.items
	if iterator.closed || cursor == nil || !iterator.hasPendingRow ||
		iterator.pendingRowOwner != source || source.nextCalls != 1 || source.releaseCalls != 0 {
		t.Fatal("transient item failure lost its list cursor, pending row, or upstream owner")
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second Next() = (ok=%v, err=%v), want another transient list item budget failure", ok, err)
	}
	if iterator.closed || iterator.items != cursor || !iterator.hasPendingRow ||
		iterator.pendingRowOwner != source || source.nextCalls != 1 || source.releaseCalls != 0 || generatedCalls != 2 {
		t.Fatal("second transient item failure replaced the cursor, lost ownership, or advanced the source")
	}

	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	output, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next() = (ok=%v, err=%v), want recovered list item", ok, err)
	}
	item, found, err := output.FieldWithContext("items", ctx)
	if err != nil || !found || item.String() != `"recovered"` {
		t.Fatalf("recovered item=%v found=%t err=%v", item, found, err)
	}
	if generatedCalls != 3 || source.nextCalls != 1 || source.releaseCalls != 1 || iterator.pendingRowOwner != nil {
		t.Fatalf("generator/source/release calls=%d/%d/%d owner retained=%t; want 3/1/1/false",
			generatedCalls, source.nextCalls, source.releaseCalls, iterator.pendingRowOwner != nil)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
}

func TestExpandListColumnRetriesCachedItemAfterConsumerRowBudgetFailure(t *testing.T) {
	generatedCalls := 0
	listData := &listGeneratorData{}
	listData.next = func(*EvaluationContext, int64) (Value, bool, error) {
		generatedCalls++
		return TextValue("cached"), true, nil
	}
	row, err := RecordValue(RecordField{Name: "items", Value: Value{kind: KindList, listGenerator: listData}})
	if err != nil {
		t.Fatal(err)
	}
	source := &expandListOwnedRowRefundFailureIterator{row: row}
	iterator := &expandListColumnIterator{inner: source, column: "items", outerColumnCount: 1}

	limited := NewEvaluationContextWithLimits(nil, 0, 4096)
	if _, ok, err := iterator.Next(limited); ok || err == nil || !isTransientEvaluationError(err) {
		t.Fatalf("limited Next() = (ok=%v, err=%v), want consumer row-budget failure", ok, err)
	}
	if iterator.closed || iterator.items == nil || !iterator.hasPendingRow ||
		iterator.pendingRowOwner != source || source.nextCalls != 1 || source.releaseCalls != 0 || generatedCalls != 1 {
		t.Fatal("row-budget failure lost the pending cursor/row or advanced the source")
	}

	// A second independent context can fail at the same publication boundary.
	// The cached item and upstream owner must survive both failures unchanged.
	limitedAgain := NewEvaluationContextWithLimits(nil, 0, 4096)
	if _, ok, err := iterator.Next(limitedAgain); ok || err == nil || !isTransientEvaluationError(err) {
		t.Fatalf("second limited Next() = (ok=%v, err=%v), want another retryable row-budget failure", ok, err)
	}
	if iterator.closed || iterator.items == nil || !iterator.hasPendingRow ||
		iterator.pendingRowOwner != source || source.nextCalls != 1 || source.releaseCalls != 0 || generatedCalls != 1 {
		t.Fatal("second row-budget failure lost the cached item/pending owner or advanced the source")
	}

	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	output, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next() = (ok=%v, err=%v), want cached item", ok, err)
	}
	item, found, err := output.FieldWithContext("items", ctx)
	if err != nil || !found || item.String() != `"cached"` {
		t.Fatalf("retried item=%v found=%t err=%v", item, found, err)
	}
	if generatedCalls != 1 || source.nextCalls != 1 || source.releaseCalls != 1 || iterator.pendingRowOwner != nil {
		t.Fatalf("generator/source/release calls=%d/%d/%d owner retained=%t; want 1/1/1/false",
			generatedCalls, source.nextCalls, source.releaseCalls, iterator.pendingRowOwner != nil)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
}
