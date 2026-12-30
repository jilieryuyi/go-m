package runtime

import (
	"context"
	"errors"
	"testing"
)

type expandTableErrorIterator struct {
	readErr  error
	closeErr error
	closed   int
}

func (it *expandTableErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.readErr
}

func (it *expandTableErrorIterator) Close() error {
	it.closed++
	return it.closeErr
}

func (it *expandTableErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestTableExpandTableColumnPreservesNestedReadAndCloseErrors(t *testing.T) {
	readErr := errors.New("nested source read failed")
	closeErr := errors.New("nested source close failed")
	iterator := &expandTableErrorIterator{readErr: readErr, closeErr: closeErr}
	nested, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewTable(
		[]TableColumn{{Name: "nested"}},
		[]Value{mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)})},
	)
	if err != nil {
		t.Fatal(err)
	}
	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, ok := expandedValue.Table()
	if !ok {
		t.Fatal("expanded value is not a table")
	}
	_, err = expanded.Materialize(NewEvaluationContext(), 0)
	if !errors.Is(err, readErr) {
		t.Fatalf("materialization error %v does not preserve nested read error", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("materialization error %v does not preserve nested close error", err)
	}
	if iterator.closed != 1 {
		t.Fatalf("nested iterator closed %d times, want exactly once", iterator.closed)
	}
}

func TestExpandTableColumnClosePreservesBothCloseErrorsAndIsIdempotent(t *testing.T) {
	nestedCloseErr := errors.New("nested close failed")
	outerCloseErr := errors.New("outer close failed")
	nested := &expandTableErrorIterator{closeErr: nestedCloseErr}
	outer := &expandTableErrorIterator{closeErr: outerCloseErr}
	it := &expandTableColumnIterator{outer: outer, nested: nested}

	err := it.Close()
	if !errors.Is(err, nestedCloseErr) {
		t.Fatalf("close error %v does not preserve nested close error", err)
	}
	if !errors.Is(err, outerCloseErr) {
		t.Fatalf("close error %v does not preserve outer close error", err)
	}
	if nested.closed != 1 || outer.closed != 1 {
		t.Fatalf("close counts nested=%d outer=%d, want 1 each", nested.closed, outer.closed)
	}
	secondCloseErr := it.Close()
	if !errors.Is(secondCloseErr, nestedCloseErr) || !errors.Is(secondCloseErr, outerCloseErr) {
		t.Fatalf("second Close() error %v does not replay both original causes", secondCloseErr)
	}
	if nested.closed != 1 || outer.closed != 1 {
		t.Fatalf("second Close() changed close counts nested=%d outer=%d", nested.closed, outer.closed)
	}
}

type expandTableTransientIterator struct {
	row    Value
	calls  int
	closed int
}

func (it *expandTableTransientIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	it.calls++
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.calls == 1 {
		return Value{}, false, context.Canceled
	}
	if it.calls == 2 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *expandTableTransientIterator) Close() error {
	it.closed++
	return nil
}

func (it *expandTableTransientIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnRetriesNestedIteratorAfterTransientFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: TextValue("kept")})
	nestedIterator := &expandTableTransientIterator{row: row}
	nested, err := NewLazyTable([]TableColumn{{Name: "value", TypeName: "text"}}, func() (TableRowIterator, error) {
		return nestedIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewTable([]TableColumn{{Name: "nested"}}, []Value{
		mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := expandedValue.Table()
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want retryable cancellation", ok, err)
	}
	if nestedIterator.closed != 0 {
		t.Fatalf("nested iterator closed after transient failure: %d", nestedIterator.closed)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want one row", ok, err)
	}
	value, found, err := got.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found || value.String() != "\"kept\"" {
		t.Fatalf("expanded value=%v found=%v err=%v; want kept", value, found, err)
	}
	if nestedIterator.calls != 2 {
		t.Fatalf("nested iterator calls=%d, want 2 (retry same logical row)", nestedIterator.calls)
	}
	if nestedIterator.closed != 0 {
		t.Fatalf("nested iterator closed before exhaustion: %d", nestedIterator.closed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%v, err=%v), want clean exhaustion", ok, err)
	}
	if nestedIterator.closed != 1 {
		t.Fatalf("nested iterator close count=%d, want 1", nestedIterator.closed)
	}
}

type expandTableSingleRowIterator struct {
	row    Value
	calls  int
	closed int
}

func (it *expandTableSingleRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}
func (it *expandTableSingleRowIterator) Close() error { it.closed++; return nil }

func (it *expandTableSingleRowIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnRetainsOuterRowWhenNestedFieldEvaluationIsTransient(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("retained")}),
	})
	if err != nil {
		t.Fatal(err)
	}

	fieldCalls := 0
	nestedThunk := NewThunk(func(*EvaluationContext) (Value, error) {
		fieldCalls++
		if fieldCalls == 1 {
			return Value{}, context.Canceled
		}
		return TableValue(nested), nil
	})
	outerRow := lazyRecordValue([]LazyRecordField{{Name: "nested", Thunk: nestedThunk}})
	outer := &expandTableSingleRowIterator{row: outerRow}
	iterator := &expandTableColumnIterator{
		outer:          outer,
		column:         "nested",
		fields:         []string{"value"},
		outputNames:    []string{"value"},
		optionalFields: map[string]bool{},
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient cancellation", ok, err)
	}
	if outer.calls != 1 {
		t.Fatalf("outer iterator calls=%d, want 1", outer.calls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want expanded row", ok, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded value found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "retained" {
		t.Fatalf("expanded value=%q, want retained", got)
	}
	if outer.calls != 1 {
		t.Fatalf("outer iterator calls after retry=%d, want 1 (same source row)", outer.calls)
	}
	if fieldCalls != 2 {
		t.Fatalf("nested field evaluations=%d, want 2", fieldCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if outer.closed != 1 {
		t.Fatalf("outer close count=%d, want 1", outer.closed)
	}
}

func TestExpandTableColumnRollsBackPerRowWorkingSetAfterTransientFieldFailure(t *testing.T) {
	fieldCalls := 0
	nestedRow := lazyRecordValue([]LazyRecordField{
		{Name: "value", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return TextValue("ready"), nil
		})},
	})
	nested, err := NewTable([]TableColumn{{Name: "value"}}, []Value{nestedRow})
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "nested", Value: TableValue(nested)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := expandedValue.Table()
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)

	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v); want transient field budget error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed expansion row = %d; want zero temporary bytes", got)
	}
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v); want row", ok, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded value found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "ready" {
		t.Fatalf("expanded value=%q; want ready", got)
	}
	// The returned row remains caller-owned and retains its normalized
	// reservation after the iterator releases its temporary working set.
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("bytes after successful expansion row = %d; want 128 retained output bytes", got)
	}
	if fieldCalls != 2 {
		t.Fatalf("nested field evaluations = %d; want 2", fieldCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExpandTableColumnReplaysSingleNestedCloseError(t *testing.T) {
	nestedCloseErr := errors.New("nested cleanup failed")
	nested := &expandTableErrorIterator{closeErr: nestedCloseErr}
	outer := &expandTableErrorIterator{}
	it := &expandTableColumnIterator{outer: outer, nested: nested}
	first := it.Close()
	second := it.Close()
	if !errors.Is(first, nestedCloseErr) || !errors.Is(second, nestedCloseErr) {
		t.Fatalf("first/second close errors = %v / %v; want original nested error on both", first, second)
	}
	if nested.closed != 1 || outer.closed != 1 {
		t.Fatalf("close counts nested=%d outer=%d; want 1 each", nested.closed, outer.closed)
	}
}

func TestExpandTableColumnNextPreservesExplicitCloseFailures(t *testing.T) {
	nestedCloseErr := errors.New("nested explicit close failed")
	outerCloseErr := errors.New("outer explicit close failed")
	nested := &expandTableErrorIterator{closeErr: nestedCloseErr}
	outer := &expandTableErrorIterator{closeErr: outerCloseErr}
	iterator := &expandTableColumnIterator{outer: outer, nested: nested}

	closeErr := iterator.Close()
	if !errors.Is(closeErr, nestedCloseErr) || !errors.Is(closeErr, outerCloseErr) {
		t.Fatalf("Close() = %v, want both nested and outer failures", closeErr)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok ||
		!errors.Is(nextErr, nestedCloseErr) || !errors.Is(nextErr, outerCloseErr) {
		t.Fatalf("Next() after Close = (ok=%v, err=%v), want both cached close failures", ok, nextErr)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok ||
		!errors.Is(nextErr, nestedCloseErr) || !errors.Is(nextErr, outerCloseErr) {
		t.Fatalf("repeated Next() after Close = (ok=%v, err=%v), want both cached close failures", ok, nextErr)
	}
	if nested.closed != 1 || outer.closed != 1 {
		t.Fatalf("close counts nested=%d outer=%d, want exactly once each", nested.closed, outer.closed)
	}
	// The nested Close failure happens during EOF handling. A later explicit
	// Close must replay the complete cleanup error set, not only the outer
	// iterator's error.
	if closeErr := iterator.Close(); !errors.Is(closeErr, nestedCloseErr) || !errors.Is(closeErr, outerCloseErr) {
		t.Fatalf("Close() after terminal Next = %v, want both nested and outer cleanup failures", closeErr)
	}
	if nested.closed != 1 || outer.closed != 1 {
		t.Fatalf("repeated Close changed counts: nested=%d outer=%d", nested.closed, outer.closed)
	}
}

func TestExpandTableColumnReturnsOuterCloseFailureAtEOF(t *testing.T) {
	closeErr := errors.New("outer EOF close failed")
	outer := &expandTableErrorIterator{closeErr: closeErr}
	iterator := &expandTableColumnIterator{outer: outer}
	for i := 0; i < 2; i++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want replayed outer close error", i+1, ok, err)
		}
	}
	if outer.closed != 1 {
		t.Fatalf("outer close count=%d, want exactly once", outer.closed)
	}
}

func TestExpandTableColumnAggregatesOuterReadAndCloseFailures(t *testing.T) {
	readErr := errors.New("outer read failed")
	closeErr := errors.New("outer cleanup failed")
	outer := &expandTableErrorIterator{readErr: readErr, closeErr: closeErr}
	iterator := &expandTableColumnIterator{outer: outer}
	for i := 0; i < 2; i++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want both terminal causes", i+1, ok, err)
		}
	}
	if outer.closed != 1 {
		t.Fatalf("outer close count=%d, want exactly once", outer.closed)
	}
}

func TestExpandTableColumnAggregatesNestedEOFAndOuterCloseFailures(t *testing.T) {
	nestedCloseErr := errors.New("nested EOF close failed")
	outerCloseErr := errors.New("outer cleanup after nested EOF failed")
	nested := &expandTableErrorIterator{closeErr: nestedCloseErr}
	outer := &expandTableErrorIterator{closeErr: outerCloseErr}
	iterator := &expandTableColumnIterator{outer: outer, nested: nested}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, nestedCloseErr) || !errors.Is(err, outerCloseErr) {
		t.Fatalf("Next() = (ok=%v, err=%v), want nested EOF and outer cleanup failures", ok, err)
	}
	if nested.closed != 1 || outer.closed != 1 {
		t.Fatalf("close counts nested=%d outer=%d, want exactly once each", nested.closed, outer.closed)
	}
}

func TestExpandTableColumnCloseClearsSchemaAndCursorReferences(t *testing.T) {
	nested := &expandCountingIterator{}
	outer := &expandCountingIterator{}
	iterator := &expandTableColumnIterator{
		outer: outer, nested: nested,
		column:         "a deliberately long nested table column name",
		columnOptional: true, fields: []string{"value"},
		outputNames: []string{"expanded"}, optionalFields: map[string]bool{"value": true},
		outerColumnCount: 7,
		pendingOuter:     TextValue("outer"), pendingSourceRow: TextValue("source"),
		hasPendingSourceRow: true, pendingNestedRow: TextValue("nested"),
		hasPendingNestedRow: true,
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.outer != nil || iterator.nested != nil || iterator.column != "" ||
		iterator.columnOptional || iterator.outerColumnCount != 0 ||
		iterator.fields != nil || iterator.outputNames != nil || iterator.optionalFields != nil {
		t.Fatalf("Close retained iterator/schema state: outer=%v nested=%v column=%q optional=%v count=%d fields=%v outputs=%v optionalFields=%v",
			iterator.outer != nil, iterator.nested != nil, iterator.column, iterator.columnOptional,
			iterator.outerColumnCount, iterator.fields, iterator.outputNames, iterator.optionalFields)
	}
	if iterator.pendingOuter.IsValid() || iterator.pendingSourceRow.IsValid() ||
		iterator.pendingNestedRow.IsValid() || iterator.hasPendingSourceRow || iterator.hasPendingNestedRow {
		t.Fatal("Close retained pending row values")
	}
	if outer.closeCalls != 1 || nested.closeCalls != 1 {
		t.Fatalf("close calls outer/nested=%d/%d, want 1 each", outer.closeCalls, nested.closeCalls)
	}
}

func TestExpandTableColumnIndependentCursorsDoNotInterfere(t *testing.T) {
	nestedRows := []Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "value", Value: TextValue("b")}),
	}
	nested, err := NewTable([]TableColumn{{Name: "value"}}, nestedRows)
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)}, RecordField{Name: "nested", Value: TableValue(nested)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := expandedValue.Table()
	first, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	second, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for _, cursor := range []TableRowIterator{first, second} {
		row, ok, err := cursor.Next(NewEvaluationContext())
		if err != nil || !ok || row.String() != `[id = 9, value = "a"]` {
			t.Fatalf("independent cursor first row = (%v,%v,%v)", row, ok, err)
		}
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	row, ok, err := second.Next(NewEvaluationContext())
	if err != nil || !ok || row.String() != `[id = 9, value = "b"]` {
		t.Fatalf("second cursor after closing first = (%v,%v,%v)", row, ok, err)
	}
	if _, ok, err := second.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("second cursor EOF = (ok=%v, err=%v)", ok, err)
	}
}

func TestExpandTableColumnClosedNextPrioritizesCloseFailuresOverCancellation(t *testing.T) {
	closeErr := errors.New("expand-table explicit close failure")
	nested := &expandTableErrorIterator{closeErr: closeErr}
	outer := &expandTableErrorIterator{}
	it := &expandTableColumnIterator{nested: nested, outer: outer}
	if err := it.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close() = %v, want close failure", err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithContext(host)
	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, err := it.Next(ctx)
		if ok || !errors.Is(err, closeErr) || errors.Is(err, context.Canceled) {
			t.Fatalf("closed Next #%d = (ok=%v, err=%v), want close failure before cancellation", attempt, ok, err)
		}
	}
	if nested.closed != 1 || outer.closed != 1 {
		t.Fatalf("Close calls nested=%d outer=%d, want exactly once each", nested.closed, outer.closed)
	}
}

func TestExpandTableColumnCleanClosedNextObservesCancellation(t *testing.T) {
	it := &expandTableColumnIterator{}
	if err := it.Close(); err != nil {
		t.Fatalf("Close() = %v, want clean close", err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, err := it.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("closed Next() = (ok=%v, err=%v), want caller cancellation after clean close", ok, err)
	}
}

type expandTableReleaseRetryIterator struct {
	row          Value
	empty        bool
	nextCalls    int
	releaseCalls int
	closeCalls   int
	releaseErr   error
	cancel       context.CancelFunc
}

func (it *expandTableReleaseRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.empty {
		return Value{}, false, nil
	}
	if it.nextCalls == 1 {
		if it.cancel != nil {
			it.cancel()
		}
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *expandTableReleaseRetryIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *expandTableReleaseRetryIterator) tableIteratorCleanupPending() bool { return false }

func (it *expandTableReleaseRetryIterator) releasePublishedRowReservation() error {
	it.releaseCalls++
	if it.releaseCalls == 1 {
		return it.releaseErr
	}
	return nil
}

func TestExpandTableColumnRetriesSourceRowReleaseBeforeAdvancing(t *testing.T) {
	releaseErr := errors.New("source row reservation refund failed")
	tests := []struct {
		name     string
		row      Value
		optional bool
	}{
		{
			name: "null nested value",
			row:  mustRecord(t, RecordField{Name: "nested", Value: NullValue()}),
		},
		{
			name:     "missing optional nested value",
			row:      mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
			optional: true,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			source := &expandTableReleaseRetryIterator{row: testCase.row, releaseErr: releaseErr}
			iterator := &expandTableColumnIterator{
				outer:          source,
				column:         "nested",
				columnOptional: testCase.optional,
			}

			_, ok, err := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(err, releaseErr) {
				t.Fatalf("first Next = (ok=%v, err=%v), want source-row release failure", ok, err)
			}
			if source.nextCalls != 1 || source.releaseCalls != 1 {
				t.Fatalf("after failed release: Next calls=%d release calls=%d, want 1/1", source.nextCalls, source.releaseCalls)
			}
			if !iterator.hasPendingSourceRow || iterator.pendingSourceOwner == nil {
				t.Fatal("failed release discarded the pending source row or its owner")
			}

			_, ok, err = iterator.Next(NewEvaluationContext())
			if err != nil || ok {
				t.Fatalf("retry Next = (ok=%v, err=%v), want clean exhaustion", ok, err)
			}
			if source.nextCalls != 2 || source.releaseCalls != 2 {
				t.Fatalf("after retry: Next calls=%d release calls=%d, want 2/2", source.nextCalls, source.releaseCalls)
			}
			if iterator.pendingSourceOwner != nil || iterator.hasPendingSourceRow {
				t.Fatal("successful retry retained the source row owner")
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
			}
		})
	}
}

func TestExpandTableColumnRetriesOuterOwnerAfterNestedEOFBeforeAdvancing(t *testing.T) {
	releaseErr := errors.New("outer row reservation refund failed")
	nested := &expandTableReleaseRetryIterator{empty: true}
	owner := &expandTableReleaseRetryIterator{empty: true, releaseErr: releaseErr}
	outer := &expandTableReleaseRetryIterator{empty: true}
	iterator := &expandTableColumnIterator{
		outer:             outer,
		nested:            nested,
		pendingOuter:      TextValue("retained outer row"),
		pendingOuterOwner: owner,
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, releaseErr) {
		t.Fatalf("first Next = (ok=%v, err=%v), want outer-owner refund failure", ok, err)
	}
	if nested.nextCalls != 1 || nested.closeCalls != 1 {
		t.Fatalf("nested calls after EOF: Next=%d Close=%d, want 1/1", nested.nextCalls, nested.closeCalls)
	}
	if owner.releaseCalls != 1 || iterator.pendingOuterOwner == nil {
		t.Fatalf("failed refund lost owner: release calls=%d owner retained=%v", owner.releaseCalls, iterator.pendingOuterOwner != nil)
	}
	if outer.nextCalls != 0 {
		t.Fatalf("outer cursor advanced %d times before owner refund succeeded", outer.nextCalls)
	}

	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want clean outer EOF", ok, err)
	}
	if owner.releaseCalls != 2 || iterator.pendingOuterOwner != nil {
		t.Fatalf("successful refund retry: calls=%d owner retained=%v, want 2/false", owner.releaseCalls, iterator.pendingOuterOwner != nil)
	}
	if outer.nextCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("outer calls after refund: Next=%d Close=%d, want 1/1", outer.nextCalls, outer.closeCalls)
	}
	if nested.closeCalls != 1 {
		t.Fatalf("nested Close calls=%d, want exactly once", nested.closeCalls)
	}
}

func TestExpandTableColumnRetainsNestedRowWhenReservationRefundFails(t *testing.T) {
	releaseErr := errors.New("nested row reservation refund failed")
	owner := &expandTableReleaseRetryIterator{
		row:        mustRecord(t, RecordField{Name: "value", Value: TextValue("nested-value")}),
		releaseErr: releaseErr,
	}
	iterator := &expandTableColumnIterator{
		column:           "nested",
		fields:           []string{"value"},
		outputNames:      []string{"expanded"},
		outerColumnCount: 2,
		pendingOuter: mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(7)},
			RecordField{Name: "nested", Value: NullValue()},
		),
		pendingNestedRow:    owner.row,
		pendingNestedOwner:  owner,
		hasPendingNestedRow: true,
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, releaseErr) {
		t.Fatalf("first Next = (ok=%v, err=%v), want nested-owner refund failure", ok, err)
	}
	if !iterator.hasPendingNestedRow || iterator.pendingNestedOwner == nil {
		t.Fatal("failed nested-row refund discarded the pending row or owner")
	}
	if got := iterator.pendingNestedRow; got.Kind() != KindRecord {
		t.Fatalf("pending nested row kind=%v, want record", got.Kind())
	}
	if owner.releaseCalls != 1 {
		t.Fatalf("nested owner release calls=%d, want 1", owner.releaseCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want retained output row", ok, err)
	}
	expanded, found, err := row.FieldWithContext("expanded", NewEvaluationContext())
	got, _ := expanded.Text()
	if err != nil || !found || got != "nested-value" {
		t.Fatalf("retry output field=(%v, found=%v, err=%v), want nested-value", expanded, found, err)
	}
	if iterator.hasPendingNestedRow || iterator.pendingNestedOwner != nil {
		t.Fatal("successful retry retained nested row or owner")
	}
	if owner.releaseCalls != 2 {
		t.Fatalf("nested owner release calls=%d, want 2", owner.releaseCalls)
	}
}

func TestExpandTableColumnResumesNestedRowAfterCancellation(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: TextValue("resumed-value")})
	nested := &expandTableReleaseRetryIterator{row: nestedRow}
	host, cancel := context.WithCancel(context.Background())
	nested.cancel = cancel
	iterator := &expandTableColumnIterator{
		nested:           nested,
		column:           "nested",
		fields:           []string{"value"},
		outputNames:      []string{"expanded"},
		outerColumnCount: 2,
		pendingOuter: mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(11)},
			RecordField{Name: "nested", Value: NullValue()},
		),
	}
	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next = (ok=%v, err=%v), want context cancellation", ok, err)
	}
	if !iterator.hasPendingNestedRow || iterator.pendingNestedOwner == nil {
		t.Fatal("cancellation discarded the acquired nested row or owner")
	}
	if nested.nextCalls != 1 {
		t.Fatalf("nested Next calls after cancellation=%d, want 1", nested.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want output row", ok, err)
	}
	expanded, found, err := row.FieldWithContext("expanded", NewEvaluationContext())
	got, _ := expanded.Text()
	if err != nil || !found || got != "resumed-value" {
		t.Fatalf("resumed output field=(%v, found=%v, err=%v), want resumed-value", expanded, found, err)
	}
	if nested.nextCalls != 1 {
		t.Fatalf("nested cursor advanced %d times, want exactly once", nested.nextCalls)
	}
	if iterator.hasPendingNestedRow || iterator.pendingNestedOwner != nil || nested.releaseCalls != 1 {
		t.Fatalf("resume cleanup state: pending=%v owner=%v releases=%d", iterator.hasPendingNestedRow, iterator.pendingNestedOwner != nil, nested.releaseCalls)
	}
}

func TestExpandTableColumnCloseRetriesAllRowOwnerRefunds(t *testing.T) {
	releaseErr := errors.New("row reservation refund failed")
	nestedOwner := &expandTableReleaseRetryIterator{releaseErr: releaseErr}
	sourceOwner := &expandTableReleaseRetryIterator{releaseErr: releaseErr}
	outerOwner := &expandTableReleaseRetryIterator{releaseErr: releaseErr}
	nested := &expandTableReleaseRetryIterator{}
	outer := &expandTableReleaseRetryIterator{}
	iterator := &expandTableColumnIterator{
		nested:              nested,
		outer:               outer,
		pendingNestedOwner:  nestedOwner,
		pendingSourceOwner:  sourceOwner,
		pendingOuterOwner:   outerOwner,
		hasPendingNestedRow: true,
		pendingNestedRow:    TextValue("pending nested row"),
		hasPendingSourceRow: true,
		pendingSourceRow:    TextValue("pending source row"),
		pendingOuter:        TextValue("pending outer row"),
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, releaseErr) {
		t.Fatalf("first Close() = %v, want row-owner refund failure", firstErr)
	}
	for name, owner := range map[string]*expandTableReleaseRetryIterator{
		"nested": nestedOwner, "source": sourceOwner, "outer": outerOwner,
	} {
		if owner.releaseCalls != 1 {
			t.Errorf("%s owner refund calls=%d, want 1", name, owner.releaseCalls)
		}
	}
	if iterator.pendingNestedOwner == nil || iterator.pendingSourceOwner == nil || iterator.pendingOuterOwner == nil {
		t.Fatal("first Close discarded a row owner whose refund failed")
	}
	if iterator.hasPendingNestedRow || iterator.hasPendingSourceRow {
		t.Fatal("Close retained row snapshots after transitioning to closed")
	}
	if nested.closeCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("first Close child calls nested=%d outer=%d, want 1/1", nested.closeCalls, outer.closeCalls)
	}

	secondErr := iterator.Close()
	if secondErr != nil {
		t.Fatalf("second Close() = %v, want successful cleanup retry", secondErr)
	}
	for name, owner := range map[string]*expandTableReleaseRetryIterator{
		"nested": nestedOwner, "source": sourceOwner, "outer": outerOwner,
	} {
		if owner.releaseCalls != 2 {
			t.Errorf("%s owner refund calls=%d, want 2", name, owner.releaseCalls)
		}
	}
	if iterator.pendingNestedOwner != nil || iterator.pendingSourceOwner != nil || iterator.pendingOuterOwner != nil {
		t.Fatal("successful repeated Close retained a row owner")
	}
	if nested.closeCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("repeated Close child calls nested=%d outer=%d, want exactly 1/1", nested.closeCalls, outer.closeCalls)
	}
}
