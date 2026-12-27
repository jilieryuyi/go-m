package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStandardLibraryTableFillUp(t *testing.T) {
	source := `Table.ToRows(Table.FillUp(Table.FromRows({{null, "A"}, {null, null}, {2, null}, {null, "B"}, {null, null}}, {"id", "name"}), {"id", "name"}))`
	got := evalToString(t, source)
	want := `{{2, "A"}, {2, "B"}, {2, "B"}, {null, "B"}, {null, null}}`
	if got != want { t.Fatalf("Table.FillUp = %s, want %s", got, want) }
}

func TestTableFillUpIsLazyAndRepeatable(t *testing.T) {
	opens := 0
	rows := []Value{}
	for _, pair := range []struct{ id, name Value }{
		{NullValue(), TextValue("first")},
		{NumberFromInt64(2), NullValue()},
		{NullValue(), NullValue()},
	} {
		row, err := RecordValue(RecordField{Name:"id", Value:pair.id}, RecordField{Name:"name", Value:pair.name})
		if err != nil { t.Fatal(err) }
		rows = append(rows, row)
	}
	source, err := NewLazyTable([]TableColumn{{Name:"id", TypeName:"number"}, {Name:"name", TypeName:"text"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"), TextValue("name"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, ok := result.Table()
	if !ok { t.Fatal("result is not a table") }
	if opens != 0 { t.Fatalf("source opened during planning: %d", opens) }
	if table.Plan().Operation != "FillUp" { t.Fatalf("plan = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil { t.Fatalf("pass %d: %v", pass, readErr) }
		if got := materialized.Rows()[0].String(); got != `[id = 2, name = "first"]` { t.Fatalf("pass %d first row = %s", pass, got) }
		if got := materialized.Rows()[2].String(); got != `[id = null, name = null]` { t.Fatalf("pass %d last row = %s", pass, got) }
	}
	if opens != 2 { t.Fatalf("source opens = %d, want 2", opens) }
}

func TestTableFillUpRejectsInvalidColumns(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name:"id", TypeName:"number"}}, nil)
	if err != nil { t.Fatal(err) }
	for _, columns := range []Value{ListValue(), ListValue(TextValue("missing")), ListValue(TextValue("id"), TextValue("id")), ListValue(TextValue(""))} {
		if _, err := tableFillUp([]Value{TableValue(table), columns}, NewEvaluationContext()); err == nil {
			t.Errorf("columns %s: expected validation error", columns.String())
		}
	}
}

type failingFillUpSourceIterator struct {
	err error
	closeErr error
	closeCalls int
}

func (it *failingFillUpSourceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.err
}

func (it *failingFillUpSourceIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *failingFillUpSourceIterator) tableIteratorCleanupPending() bool { return false }

func TestTableFillUpCloseBeforeDemandPreventsSourceOpen(t *testing.T) {
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }
	iterator := &fillUpTableIterator{source: source, selected: map[string]struct{}{"id": {}}}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if opens != 0 { t.Fatalf("source opens after early Close = %d, want 0", opens) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after Close = (ok=%v, err=%v), want clean closed state", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatalf("repeated Close: %v", err) }
	if opens != 0 { t.Fatalf("source opened after closed Next: %d", opens) }
}

func TestTableFillUpPermanentSourceFailureClosesOnceAndReplays(t *testing.T) {
	sourceErr := errors.New("fill-up source failed")
	sourceIterator := &failingFillUpSourceIterator{err: sourceErr}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	value, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, sourceErr) { t.Fatalf("first Next = (ok=%v, err=%v), want source failure", ok, firstErr) }
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, sourceErr) { t.Fatalf("second Next = (ok=%v, err=%v), want replayed terminal failure", ok, secondErr) }
	if sourceIterator.closeCalls != 1 { t.Fatalf("source Close calls = %d, want exactly 1", sourceIterator.closeCalls) }
}

type exhaustedFillUpSourceIterator struct {
	closeErr error
	closeCalls int
}

func (it *exhaustedFillUpSourceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *exhaustedFillUpSourceIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *exhaustedFillUpSourceIterator) tableIteratorCleanupPending() bool { return false }

func TestTableFillUpSourceCloseFailureIsNotRetried(t *testing.T) {
	closeErr := errors.New("fill-up source close failed")
	sourceIterator := &exhaustedFillUpSourceIterator{closeErr: closeErr}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	value, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, closeErr) { t.Fatalf("first Next = (ok=%v, err=%v), want source close failure", ok, firstErr) }
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, closeErr) { t.Fatalf("second Next = (ok=%v, err=%v), want replayed close failure", ok, secondErr) }
	if sourceIterator.closeCalls != 1 { t.Fatalf("source Close calls = %d, want exactly 1", sourceIterator.closeCalls) }
}

type retryFillUpSourceIterator struct {
	rows []Value
	index int
	nextCalls int
	failOnce error
	closeCalls int
}

func (it *retryFillUpSourceIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.failOnce != nil {
		err := it.failOnce
		it.failOnce = nil
		return Value{}, false, err
	}
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *retryFillUpSourceIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *retryFillUpSourceIterator) tableIteratorCleanupPending() bool { return false }

func TestTableFillUpTransientSourceFailureResumesWithoutSkipping(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NullValue()})
	if err != nil { t.Fatal(err) }
	sourceIterator := &retryFillUpSourceIterator{rows: []Value{row}, failOnce: context.Canceled}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	value, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient cancellation", ok, err)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want retained row", ok, err) }
	id, found := got.Field("id")
	if !found || id.Kind() != KindNull { t.Fatalf("retry row id = %v found=%v, want null", id, found) }
	if sourceIterator.index != 1 { t.Fatalf("source index = %d, want exactly one consumed row", sourceIterator.index) }
}

func TestTableFillUpByteBudgetFailureRetainsPendingRow(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(17)})
	if err != nil { t.Fatal(err) }
	sourceIterator := &retryFillUpSourceIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	value, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	small := NewEvaluationContextWithLimits(nil, 10, 1)
	if _, ok, err := iterator.Next(small); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want byte budget failure", ok, err)
	}
	if sourceIterator.index != 1 { t.Fatalf("source index after budget failure = %d, want 1", sourceIterator.index) }
	large := NewEvaluationContextWithLimits(nil, 10, 1024)
	got, ok, err := iterator.Next(large)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want retained row", ok, err) }
	id, found := got.Field("id")
	if !found || id.String() != "17" { t.Fatalf("retry row id = %v found=%v, want 17", id, found) }
	if sourceIterator.index != 1 { t.Fatalf("source index after retry = %d, want no duplicate source read", sourceIterator.index) }
}


type cancelAfterYieldFillUpIterator struct {
	row        Value
	cancel     context.CancelFunc
	nextCalls  int
	closeCalls int
}

func (it *cancelAfterYieldFillUpIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *cancelAfterYieldFillUpIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *cancelAfterYieldFillUpIterator) tableIteratorCleanupPending() bool { return false }

func TestTableFillUpCancellationAfterYieldRetainsPendingRowForRetry(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(29)})
	if err != nil { t.Fatal(err) }
	sourceIterator := &cancelAfterYieldFillUpIterator{row: row, cancel: cancel}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	value, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation after source yielded", ok, err)
	}
	if sourceIterator.nextCalls != 1 || sourceIterator.closeCalls != 0 {
		t.Fatalf("source after canceled yield: Next=%d Close=%d, want 1/0", sourceIterator.nextCalls, sourceIterator.closeCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want retained row", ok, err) }
	id, found := got.Field("id")
	if !found || id.String() != "29" { t.Fatalf("retry row id = %v found=%v, want 29", id, found) }
	if sourceIterator.nextCalls != 2 || sourceIterator.closeCalls != 1 {
		t.Fatalf("source after retry: Next=%d Close=%d, want 2/1", sourceIterator.nextCalls, sourceIterator.closeCalls)
	}
}


func TestTableFillUpTransfersRetainedBufferBudgetToRetryContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(31)})
	if err != nil { t.Fatal(err) }
	sourceIterator := &cancelAfterYieldFillUpIterator{row: row, cancel: cancel}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	value, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation after retaining row", ok, err)
	}
	if sourceIterator.nextCalls != 1 { t.Fatalf("source reads after cancellation = %d, want 1", sourceIterator.nextCalls) }

	small := NewEvaluationContextWithLimits(nil, 10, 1)
	if _, ok, err := iterator.Next(small); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("small-context retry = (ok=%v, err=%v), want retained-buffer budget failure", ok, err)
	}
	if sourceIterator.nextCalls != 1 { t.Fatalf("source reads after rejected reservation = %d, want 1", sourceIterator.nextCalls) }

	large := NewEvaluationContextWithLimits(nil, 10, 2048)
	got, ok, err := iterator.Next(large)
	if err != nil || !ok { t.Fatalf("large-context retry = (ok=%v, err=%v), want retained row", ok, err) }
	id, found := got.Field("id")
	if !found || id.String() != "31" { t.Fatalf("retried row id = %v found=%v, want 31", id, found) }
	if sourceIterator.nextCalls != 2 || sourceIterator.closeCalls != 1 {
		t.Fatalf("source lifecycle after retry: Next=%d Close=%d, want 2/1", sourceIterator.nextCalls, sourceIterator.closeCalls)
	}
}

func TestTableFillUpReverseScratchBudgetTransfersOnRetry(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NullValue()})
	if err != nil { t.Fatal(err) }
	sourceIterator := &retryFillUpSourceIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return sourceIterator, nil })
	if err != nil { t.Fatal(err) }
	value, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	// The retained row and carry-state fit, but the reverse working set does not.
	// 400 bytes admits the source validator's second schema-index probe
	// (after the retained FillUp row and backing slot are charged), but not
	// the reverse carry-state plus per-row scratch peak. A 300-byte limit
	// fails before the EOF probe and therefore tests row admission instead.
	small := NewEvaluationContextWithLimits(nil, 10, 400)
	_, firstOK, firstErr := iterator.Next(small)
	if firstOK || !errors.Is(firstErr, ErrEvaluationByteLimit) {
		t.Fatalf("small-context Next = (ok=%v, err=%v), want reverse scratch budget failure", firstOK, firstErr)
	}
	if sourceIterator.index != 1 || sourceIterator.nextCalls != 2 || sourceIterator.closeCalls != 1 {
		t.Logf("FillUp first budget failure: err=%v context-bytes=%d", firstErr, small.BytesConsumed())
		var dump func(TableRowIterator, int)
		dump = func(current TableRowIterator, depth int) {
			if current == nil || depth > 12 { return }
			t.Logf("FillUp budget iterator[%d]: type=%T", depth, current)
			switch current := current.(type) {
			case *validatingTableIterator:
				t.Logf("  validator closed=%t pending=%t normalized=%t indexToken=%t publishedToken=%t pendingToken=%t terminal=%v close=%v childPending=%v",
					current.closed, current.hasPendingRow, current.pendingRowNormalized,
					current.indexReservation != nil, current.publishedRowReservation != nil,
					current.pendingRowReservation != nil, current.terminalErr, current.closeErr, current.pendingChildErr)
				dump(current.inner, depth+1)
			case *deferredTableIterator:
				dump(current.inner, depth+1)
			case *fillUpTableIterator:
				t.Logf("  FillUp initialized=%t sourceDone=%t source=%T pendingRow=%t pendingReserved=%t reservation=%t rows=%d capacity=%d capacityBytes=%d reverse=%d terminal=%v close=%v",
					current.initialized, current.sourceDone, current.sourceIterator, current.hasPendingRow,
					current.pendingRowReserved, current.reservation != nil, len(current.rows), cap(current.rows),
					current.rowsCapacityBytes, current.nextReverse, current.terminalErr, current.closeErr)
				dump(current.sourceIterator, depth+1)
			case *conditionTableIterator:
				dump(current.inner, depth+1)
			case *tableViewIterator:
				dump(current.inner, depth+1)
			}
		}
		dump(iterator, 0)
		t.Fatalf("source after reverse budget failure: rows=%d Next calls=%d Close calls=%d, want 1/2/1 (one row plus EOF probe)", sourceIterator.index, sourceIterator.nextCalls, sourceIterator.closeCalls)
	}
	large := NewEvaluationContextWithLimits(nil, 10, 1024)
	got, ok, err := iterator.Next(large)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err) }
	id, found := got.Field("id")
	if !found || id.Kind() != KindNull { t.Fatalf("retried id = %v found=%v, want null", id, found) }
	if sourceIterator.index != 1 || sourceIterator.nextCalls != 2 || sourceIterator.closeCalls != 1 {
		t.Fatalf("source after successful retry: rows=%d Next calls=%d Close calls=%d, want unchanged 1/2/1", sourceIterator.index, sourceIterator.nextCalls, sourceIterator.closeCalls)
	}
}

func TestTableFillUpRowCapacityBudgetFailureRetainsPendingRow(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(41)})
	if err != nil { t.Fatal(err) }
	sourceIterator := &retryFillUpSourceIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return sourceIterator, nil })
	if err != nil { t.Fatal(err) }
	value, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 150)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("small-context Next = (ok=%v, err=%v), want row-capacity budget failure", ok, err)
	}
	if sourceIterator.index != 1 { t.Fatalf("source index after capacity failure = %d, want 1", sourceIterator.index) }
	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 2048))
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want retained row", ok, err) }
	id, found := got.Field("id")
	if !found || id.String() != "41" { t.Fatalf("retry id = %v found=%v, want 41", id, found) }
	if sourceIterator.index != 1 { t.Fatalf("source index after retry = %d, want no duplicate read", sourceIterator.index) }
}

func TestTableFillUpRetainedBudgetTransfersAcrossRepeatedContextRetries(t *testing.T) {
	iterator := &fillUpTableIterator{}
	first := NewEvaluationContextWithLimits(nil, 10, 512)
	second := NewEvaluationContextWithLimits(nil, 10, 512)
	tooSmall := NewEvaluationContextWithLimits(nil, 10, 32)
	final := NewEvaluationContextWithLimits(nil, 10, 512)
	if err := iterator.reserveRetainedBytes(first, 128); err != nil { t.Fatal(err) }
	if err := iterator.reserveRetainedBytes(second, 0); err != nil { t.Fatal(err) }
	if err := first.consumeBytes(512); err != nil { t.Fatalf("first context retained stale reservation: %v", err) }
	if err := second.consumeBytes(385); !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("second context did not retain transferred 128-byte charge: %v", err) }
	if err := iterator.reserveRetainedBytes(tooSmall, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized transfer error = %v, want byte limit", err)
	}
	if err := second.consumeBytes(385); !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("failed transfer dropped original reservation: %v", err) }
	if err := iterator.reserveRetainedBytes(final, 0); err != nil { t.Fatalf("final retry transfer: %v", err) }
	if err := final.consumeBytes(385); !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("final context did not own transferred charge: %v", err) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if err := final.consumeBytes(512); err != nil { t.Fatalf("Close did not release final context reservation: %v", err) }
}

func TestTableFillUpCloseReleasesAllRetainedReservationsExactlyOnce(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 512)
	iterator := &fillUpTableIterator{
		rows: make([]Value, 0, 4),
		output: []Value{NullValue()},
		pendingRow: TextValue("pending"),
		hasPendingRow: true,
	}
	if err := iterator.reserveRetainedBytes(ctx, 160); err != nil { t.Fatal(err) }
	iterator.rowsCapacityBytes = 64
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if err := ctx.consumeBytes(512); err != nil { t.Fatalf("Close did not release retained reservations: %v", err) }
	if iterator.rows != nil || iterator.output != nil || iterator.hasPendingRow {
		t.Fatal("Close did not clear retained row/output state")
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	// The first consume exhausted the budget. A second Close must not
	// release the same retained reservation again, which would incorrectly
	// make additional budget available.
	if err := ctx.consumeBytes(1); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("repeated Close changed released budget: consume after full budget = %v, want byte budget failure", err)
	}
}
