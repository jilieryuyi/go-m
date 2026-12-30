package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestDistinctSortCompositionDoesNotLeakTemporaryWorkingSet(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("three")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("one")}),
		// Table.Distinct keys on every column, so the duplicate row must repeat
		// the whole record rather than only the id.
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("three")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("two")}),
	})
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 1000, 1<<20)
	distinct, err := source.Distinct(ctx)
	if err != nil { t.Fatalf("Distinct: %v", err) }
	if distinct.RowCount() != 3 { t.Fatalf("Distinct rows=%d, want 3", distinct.RowCount()) }

	beforeFirstSort := ctx.BytesConsumed()
	first, err := distinct.SortBy(ctx, []SortCriterion{{Column: "id"}}, Value{})
	if err != nil { t.Fatalf("first SortBy: %v", err) }
	firstDelta := ctx.BytesConsumed() - beforeFirstSort
	if firstDelta <= 0 { t.Fatalf("first SortBy retained output charge=%d, want positive", firstDelta) }

	beforeSecondSort := ctx.BytesConsumed()
	second, err := first.SortBy(ctx, []SortCriterion{{Column: "id"}}, Value{})
	if err != nil { t.Fatalf("second SortBy: %v", err) }
	secondDelta := ctx.BytesConsumed() - beforeSecondSort
	if secondDelta != firstDelta {
		t.Fatalf("repeated SortBy retained charge=%d, first=%d; temporary working set may have leaked", secondDelta, firstDelta)
	}
	if second.RowCount() != 3 { t.Fatalf("sorted rows=%d, want 3", second.RowCount()) }
	for i, want := range []string{"1", "2", "3"} {
		value, found := second.rows[i].Field("id")
		if !found || value.String() != want { t.Fatalf("row %d id=%v found=%v, want %s", i, value, found, want) }
	}
}

func TestExpandUnpivotCombineCompositionReleasesTemporaryWorkingSets(t *testing.T) {

	source, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name:"id", Value:NumberFromInt64(7)},
			RecordField{Name:"items", Value:ListValue(TextValue("a"), TextValue("b"))},
		),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 1000, 1<<20)
	var releaseEvents []string
	restoreReleaseObserver := setRetainedByteReservationReleaseObserver(func(event retainedByteReservationReleaseObservation) {
		if event.context != ctx { return }
		releaseEvents = append(releaseEvents, fmt.Sprintf("%s token=%p owner=%p bytes=%d balance=%d->%d err=%v callsite=%s",
			event.operation, event.reservation, event.context, event.bytes, event.before, event.after, event.err, event.callsite))
	})
	defer restoreReleaseObserver()

	expandedValue, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, ctx)
	if err != nil { t.Fatalf("ExpandListColumn: %v", err) }
	expanded, ok := expandedValue.Table()
	if !ok { t.Fatal("ExpandListColumn did not return a table") }
	wantRetainedSchemaBytes := int64(len(expanded.columns)) * 48
	t.Logf("after ExpandListColumn construction: bytes=%d rows=%d", ctx.BytesConsumed(), ctx.RowsConsumed())
	if got := ctx.BytesConsumed(); got != wantRetainedSchemaBytes {
		t.Fatalf("ExpandListColumn construction bytes=%d, want retained schema bytes %d", got, wantRetainedSchemaBytes)
	}
	unpivoted, err := expanded.UnpivotLazy([]string{"items"}, "attribute", "value", false)
	if err != nil { t.Fatalf("Unpivot: %v", err) }
	t.Logf("after Unpivot construction: bytes=%d rows=%d", ctx.BytesConsumed(), ctx.RowsConsumed())
	if got := ctx.BytesConsumed(); got != wantRetainedSchemaBytes {
		t.Fatalf("Unpivot construction bytes=%d, want unchanged Expand schema bytes %d", got, wantRetainedSchemaBytes)
	}
	beforeCombineBytes, beforeCombineRows := ctx.BytesConsumed(), ctx.RowsConsumed()
	t.Logf("immediately before Combine: bytes=%d rows=%d", beforeCombineBytes, beforeCombineRows)
	combinedValue, err := tableCombine([]Value{ListValue(TableValue(unpivoted), TableValue(unpivoted))}, ctx)
	if err != nil { t.Fatalf("Combine: %v", err) }
	combined, ok := combinedValue.Table()
	if !ok { t.Fatal("Combine did not return a table") }
	t.Logf("after Combine construction: bytes=%d rows=%d", ctx.BytesConsumed(), ctx.RowsConsumed())
	if got := ctx.BytesConsumed(); got != beforeCombineBytes {
		t.Fatalf("Combine retained temporary input-list bytes=%d, want unchanged %d", got, beforeCombineBytes)
	}
	if got := ctx.RowsConsumed(); got != beforeCombineRows {
		t.Fatalf("Combine consumed temporary input-list rows=%d, want unchanged %d", got, beforeCombineRows)
	}
	iterator, err := combined.Iterate()
	if err != nil { t.Fatal(err) }
	rows := 0
	preNextOwnerSnapshots := ""
	for {
		beforeNextBytes := ctx.BytesConsumed()
		preNextOwnerSnapshots = p10802CompositionReservationOwners(iterator)
		_, ok, nextErr := invokeTableIteratorNextOwned(iterator, ctx)
		if nextErr != nil {
			t.Fatalf("Next row %d: %v; bytes before=%d after=%d; owners before=%s; owners after=%s",
				rows, nextErr, beforeNextBytes, ctx.BytesConsumed(), preNextOwnerSnapshots, p10802CompositionReservationOwners(iterator))
		}
		if !ok {
			t.Logf("composition EOF boundary: before Next=%d after Next=%d; owners before=%s; owners after=%s",
				beforeNextBytes, ctx.BytesConsumed(), preNextOwnerSnapshots, p10802CompositionReservationOwners(iterator))
			break
		}
		rows++
		beforeReleaseBytes := ctx.BytesConsumed()
		ownersBeforeOutputRelease := p10802CompositionReservationOwners(iterator)
		if releaseErr := releaseOwnedTableIteratorRow(iterator); releaseErr != nil {
			t.Fatalf("release composed output row %d: %v; bytes before=%d after=%d; owners=%s",
				rows-1, releaseErr, beforeReleaseBytes, ctx.BytesConsumed(), ownersBeforeOutputRelease)
		}
		t.Logf("composed row %d: before Next=%d after Next=%d after output release=%d; owners before Next=%s; before output release=%s; after output release=%s",
			rows-1, beforeNextBytes, beforeReleaseBytes, ctx.BytesConsumed(),
			preNextOwnerSnapshots, ownersBeforeOutputRelease, p10802CompositionReservationOwners(iterator))
	}
	if rows != 4 { t.Fatalf("composed row count=%d, want 4", rows) }
	t.Logf("after composed pipeline EOF: bytes=%d rows=%d; reservation Release observations: %s",
		ctx.BytesConsumed(), ctx.RowsConsumed(), strings.Join(releaseEvents, " | "))
	// ExpandListColumn retains its two-column lazy output schema reservation
	// (48 bytes per column) for the lifetime of the returned table. The
	// iterator's temporary working sets and owned rows must be gone at EOF,
	// while that table-level schema charge remains unchanged.
	if got := ctx.BytesConsumed(); got != wantRetainedSchemaBytes {
		t.Fatalf("temporary bytes after composed pipeline EOF=%d, want only retained Expand schema bytes %d; releases=%s; pre-EOF owners=%s; post-EOF owners=%s",
			got, wantRetainedSchemaBytes, strings.Join(releaseEvents, " | "),
			preNextOwnerSnapshots, p10802CompositionReservationOwners(iterator))
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != wantRetainedSchemaBytes {
		t.Fatalf("bytes after explicit iterator Close=%d, want retained Expand schema bytes %d", got, wantRetainedSchemaBytes)
	}
	t.Logf("after explicit iterator Close: bytes=%d rows=%d", ctx.BytesConsumed(), ctx.RowsConsumed())
}


type compositionCountAccumulator struct { count int64 }
func (a *compositionCountAccumulator) Add(Value, *EvaluationContext) error { a.count++; return nil }
func (a *compositionCountAccumulator) Result(*EvaluationContext) (Value, error) { return NumberFromInt64(a.count), nil }

func assertComposedOperatorBudget(t *testing.T, context *EvaluationContext, baseline int64, source, result *Table, operation string) {
 t.Helper()
 expected := NewEvaluationContext()
 if _, err := newTableWithContext(result.columns, result.rows, expected); err != nil { t.Fatalf("rebuild %s output budget: %v", operation, err) }
 validationBytes := blockingOperatorValidationBytes(t, source)
 want := baseline + expected.BytesConsumed() + validationBytes
 if got := context.BytesConsumed(); got != want { t.Fatalf("%s retained bytes=%d, want prior %d + output %d + source validation %d = %d", operation, got, baseline, expected.BytesConsumed(), validationBytes, want) }
}

func TestGroupDistinctSortCompositionReleasesEachTemporaryWorkingSet(t *testing.T) {
 source, err := TableFromRecords([]Value{
  mustRecord(t, RecordField{Name:"key", Value:TextValue("b")}),
  mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
  mustRecord(t, RecordField{Name:"key", Value:TextValue("b")}),
  mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
 })
 if err != nil { t.Fatal(err) }
 ctx := NewEvaluationContextWithLimits(nil, 1000, 1<<20)
 grouped, stats, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
  Name:"count", NewAccumulator:func() TableAccumulator { return &compositionCountAccumulator{} },
 }}, GroupKindGlobal)
 if err != nil { t.Fatalf("GroupIncremental: %v", err) }
 if grouped.RowCount() != 2 || stats.Groups != 2 || stats.AccumulatorAdds != 4 {
  t.Fatalf("GroupIncremental rows/stats = %d/%#v, want 2 groups and 4 adds", grouped.RowCount(), stats)
 }
 groupOutputContext := NewEvaluationContext()
 if _, err := newTableWithContext(grouped.columns, grouped.rows, groupOutputContext); err != nil { t.Fatal(err) }
 if got, want := ctx.BytesConsumed(), groupOutputContext.BytesConsumed(); got != want {
  t.Fatalf("after GroupIncremental retained bytes=%d, want output-only %d", got, want)
 }

 beforeDistinct := ctx.BytesConsumed()
 distinct, err := grouped.Distinct(ctx)
 if err != nil { t.Fatalf("Distinct after GroupIncremental: %v", err) }
 if distinct.RowCount() != 2 { t.Fatalf("Distinct rows=%d, want 2", distinct.RowCount()) }
 assertComposedOperatorBudget(t, ctx, beforeDistinct, grouped, distinct, "GroupIncremental -> Distinct")

 beforeSort := ctx.BytesConsumed()
 sorted, err := distinct.SortBy(ctx, []SortCriterion{{Column:"key"}}, Value{})
 if err != nil { t.Fatalf("SortBy after Distinct: %v", err) }
 if sorted.RowCount() != 2 { t.Fatalf("SortBy rows=%d, want 2", sorted.RowCount()) }
 assertComposedOperatorBudget(t, ctx, beforeSort, distinct, sorted, "GroupIncremental -> Distinct -> SortBy")
 for i, want := range []string{"a", "b"} {
  value, found := sorted.rows[i].Field("key")
  got, isText := value.Text()
  if !found || !isText || got != want {
   t.Fatalf("sorted row %d key=%v found=%v text=%v, want %q", i, value, found, isText, want)
  }
 }
}


type unpivotOwnedRowTestIterator struct {
	rows []Value
	index int
	releases int
	ownedNextCalls int
	unownedNextCalls int
	closed bool
	releaseFailure error
}

func (it *unpivotOwnedRowTestIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.unownedNextCalls++
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *unpivotOwnedRowTestIterator) nextOwned(ctx *EvaluationContext) (Value, bool, error) {
	it.ownedNextCalls++
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *unpivotOwnedRowTestIterator) Close() error {
	it.closed = true
	return nil
}

func (it *unpivotOwnedRowTestIterator) tableIteratorCleanupPending() bool {
	return !it.closed
}

func (it *unpivotOwnedRowTestIterator) releasePublishedRowReservation() error {
	it.releases++
	if it.releaseFailure != nil {
		err := it.releaseFailure
		it.releaseFailure = nil
		return err
	}
	return nil
}

func TestValidatingIteratorPropagatesOwnedRowToNestedIterator(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: TextValue("owned")})
	source := &unpivotOwnedRowTestIterator{rows: []Value{row}}
	iterator := &validatingTableIterator{
		inner: source,
		columns: []TableColumn{{Name: "value", TypeName: "text"}},
	}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1<<20)

	got, ok, err := iterator.nextOwned(ctx)
	if err != nil || !ok {
		t.Fatalf("nextOwned = (ok=%t, err=%v), want row", ok, err)
	}
	if source.ownedNextCalls != 1 || source.unownedNextCalls != 0 {
		t.Fatalf("nested Next calls: owned=%d unowned=%d, want 1 owned and 0 unowned", source.ownedNextCalls, source.unownedNextCalls)
	}
	value, found := got.Field("value")
	text, isText := value.Text()
	if !found || !isText || text != "owned" {
		t.Fatalf("published row value=%v found=%t text=%t, want text owned", value, found, isText)
	}
	if err := releaseOwnedTableIteratorRow(iterator); err != nil {
		t.Fatalf("release nested owned row: %v", err)
	}
	if source.releases != 1 {
		t.Fatalf("nested published-row releases=%d, want 1", source.releases)
	}
}

func TestUnpivotReleasesEachOwnedSourceRow(t *testing.T) {
	first := mustRecord(t,
		RecordField{Name: "a", Value: TextValue("a1")},
		RecordField{Name: "b", Value: TextValue("b1")},
	)
	second := mustRecord(t,
		RecordField{Name: "a", Value: TextValue("a2")},
		RecordField{Name: "b", Value: TextValue("b2")},
	)
	source := &unpivotOwnedRowTestIterator{rows: []Value{first, second}}
	iterator := &unpivotTableIterator{
		inner: source,
		unpivotColumns: []string{"a", "b"},
		attributeName: "attribute",
		valueName: "value",
		sourceColumnCount: 2,
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)

	for i, want := range []string{"a1", "b1", "a2", "b2"} {
		row, ok, err := iterator.Next(ctx)
		if err != nil || !ok {
			t.Fatalf("Next %d = (ok=%t, err=%v), want row", i, ok, err)
		}
		value, found := row.Field("value")
		got, isText := value.Text()
		if !found || !isText || got != want {
			t.Fatalf("Next %d value=%v found=%t text=%t, want %q", i, value, found, isText, want)
		}
		wantReleases := i / 2
		if source.releases != wantReleases {
			t.Fatalf("after output %d source-row releases=%d, want %d", i, source.releases, wantReleases)
		}
	}
	if _, ok, err := iterator.Next(ctx); err != nil || ok {
		t.Fatalf("EOF = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if source.releases != 2 {
		t.Fatalf("source-row releases=%d, want 2", source.releases)
	}
	if source.ownedNextCalls != 3 || source.unownedNextCalls != 0 {
		t.Fatalf("source Next calls: owned=%d unowned=%d; want 3 owned calls (2 rows + EOF) and 0 unowned", source.ownedNextCalls, source.unownedNextCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary bytes after Unpivot EOF=%d, want 0", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after EOF: %v", err)
	}
}

func TestUnpivotRetriesSourceRowReleaseAtNextRowBoundary(t *testing.T) {
	first := mustRecord(t,
		RecordField{Name: "a", Value: TextValue("a1")},
		RecordField{Name: "b", Value: TextValue("b1")},
	)
	second := mustRecord(t,
		RecordField{Name: "a", Value: TextValue("a2")},
		RecordField{Name: "b", Value: TextValue("b2")},
	)
	failure := errors.New("injected Unpivot row-boundary release failure")
	source := &unpivotOwnedRowTestIterator{rows: []Value{first, second}, releaseFailure: failure}
	iterator := &unpivotTableIterator{
		inner: source,
		unpivotColumns: []string{"a", "b"},
		attributeName: "attribute",
		valueName: "value",
		sourceColumnCount: 2,
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)

	for i, want := range []string{"a1", "b1"} {
		row, ok, err := iterator.Next(ctx)
		if err != nil || !ok {
			t.Fatalf("Next %d = (ok=%t, err=%v), want row", i, ok, err)
		}
		value, found := row.Field("value")
		got, isText := value.Text()
		if !found || !isText || got != want {
			t.Fatalf("Next %d value=%v found=%t text=%t, want %q", i, value, found, isText, want)
		}
	}

	if _, ok, err := iterator.Next(ctx); !errors.Is(err, failure) || ok {
		t.Fatalf("row-boundary Next = (ok=%t, err=%v), want injected release failure", ok, err)
	}
	if iterator.pendingRowOwner == nil || source.releases != 1 {
		t.Fatalf("failed row-boundary release lost ownership: owner=%v releases=%d", iterator.pendingRowOwner, source.releases)
	}
	if source.ownedNextCalls != 1 {
		t.Fatalf("source owned Next calls after failed release=%d, want 1", source.ownedNextCalls)
	}

	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next after release retry = (ok=%t, err=%v), want second row", ok, err)
	}
	value, found := row.Field("value")
	got, isText := value.Text()
	if !found || !isText || got != "a2" {
		t.Fatalf("retried Next value=%v found=%t text=%t, want a2", value, found, isText)
	}
	if iterator.pendingRowOwner != source || source.releases != 2 {
		t.Fatalf("successful row-boundary retry owner=%v releases=%d, want current second-row owner and 2 releases", iterator.pendingRowOwner, source.releases)
	}
	if source.ownedNextCalls != 2 || source.unownedNextCalls != 0 {
		t.Fatalf("source Next calls after retry: owned=%d unowned=%d, want 2 owned and 0 unowned", source.ownedNextCalls, source.unownedNextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after boundary retry: %v", err)
	}
	if source.releases != 3 {
		t.Fatalf("source-row releases after Close=%d, want 3", source.releases)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary bytes after boundary retry Close=%d, want 0", got)
	}
}

func TestUnpivotCloseReleasesPartiallyConsumedSourceRow(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "a", Value: TextValue("a1")},
		RecordField{Name: "b", Value: TextValue("b1")},
	)
	source := &unpivotOwnedRowTestIterator{rows: []Value{row}}
	iterator := &unpivotTableIterator{
		inner: source,
		unpivotColumns: []string{"a", "b"},
		attributeName: "attribute",
		valueName: "value",
		sourceColumnCount: 2,
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("first Next = (ok=%t, err=%v), want row", ok, err)
	}
	if source.releases != 0 {
		t.Fatalf("source row released before its selected columns were consumed: %d", source.releases)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.releases != 1 {
		t.Fatalf("source-row releases after Close=%d, want 1", source.releases)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary bytes after partial Unpivot Close=%d, want 0", got)
	}
}


func TestUnpivotCloseRetriesSourceRowRelease(t *testing.T) {
	failure := errors.New("injected Unpivot source-row release failure")
	row := mustRecord(t,
		RecordField{Name: "a", Value: TextValue("a1")},
		RecordField{Name: "b", Value: TextValue("b1")},
	)
	source := &unpivotOwnedRowTestIterator{rows: []Value{row}, releaseFailure: failure}
	iterator := &unpivotTableIterator{
		inner: source,
		unpivotColumns: []string{"a", "b"},
		attributeName: "attribute",
		valueName: "value",
		sourceColumnCount: 2,
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("first Next = (ok=%t, err=%v), want row", ok, err)
	}
	if err := iterator.Close(); !errors.Is(err, failure) {
		t.Fatalf("first Close=%v, want injected release failure", err)
	}
	if iterator.pendingRowOwner == nil || source.releases != 1 {
		t.Fatalf("first Close lost source-row ownership: owner=%v releases=%d", iterator.pendingRowOwner, source.releases)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close=%v, want successful release", err)
	}
	if iterator.pendingRowOwner != nil || source.releases != 2 {
		t.Fatalf("retry Close did not finish source-row release: owner=%v releases=%d", iterator.pendingRowOwner, source.releases)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary bytes after retry Close=%d, want 0", got)
	}
}


func TestComposedTableIteratorsRetainNilClosePendingChildren(t *testing.T) {
	t.Run("expand-list", func(t *testing.T) {
		child := &p3706NilClosePendingIterator{pending: true}
		iterator := &expandListColumnIterator{inner: child}
		if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
			t.Fatalf("first Close=%v, want retained cleanup diagnostic", err)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatal("ExpandListColumn detached child while cleanup remained pending")
		}
		child.pending = false
		if err := iterator.Close(); err != nil {
			t.Fatalf("retry Close=%v", err)
		}
		if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
			t.Fatal("ExpandListColumn retained child after cleanup completed")
		}
	})
	t.Run("unpivot", func(t *testing.T) {
		child := &p3706NilClosePendingIterator{pending: true}
		iterator := &unpivotTableIterator{inner: child}
		if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
			t.Fatalf("first Close=%v, want retained cleanup diagnostic", err)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatal("Unpivot detached child while cleanup remained pending")
		}
		child.pending = false
		if err := iterator.Close(); err != nil {
			t.Fatalf("retry Close=%v", err)
		}
		if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
			t.Fatal("Unpivot retained child after cleanup completed")
		}
	})
	t.Run("fill-up", func(t *testing.T) {
		child := &p3706NilClosePendingIterator{pending: true}
		iterator := &fillUpTableIterator{sourceIterator: child}
		if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
			t.Fatalf("first Close=%v, want retained cleanup diagnostic", err)
		}
		if iterator.sourceIterator != child || !iterator.tableIteratorCleanupPending() {
			t.Fatal("FillUp detached source while cleanup remained pending")
		}
		child.pending = false
		if !iterator.tableIteratorCleanupPending() {
			t.Fatal("FillUp stopped reporting retained source before retry Close")
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("retry Close=%v", err)
		}
		if iterator.sourceIterator != nil || iterator.tableIteratorCleanupPending() {
			t.Fatal("FillUp retained source after cleanup completed")
		}
	})
}


type p3709OwnedRowReleaseAfterCloseIterator struct {
	closed bool
	closeCalls int
	releaseCalls int
}

func (it *p3709OwnedRowReleaseAfterCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}
func (it *p3709OwnedRowReleaseAfterCloseIterator) Close() error {
	it.closeCalls++
	it.closed = true
	return nil
}
func (it *p3709OwnedRowReleaseAfterCloseIterator) releasePublishedRowReservation() error {
	it.releaseCalls++
	if !it.closed {
		return errors.New("published row remains owned until child Close")
	}
	return nil
}
func (it *p3709OwnedRowReleaseAfterCloseIterator) tableIteratorCleanupPending() bool {
	return !it.closed
}

func TestExpandListAndUnpivotRetryOwnedRowRefundAfterChildClose(t *testing.T) {
	t.Run("expand-list", func(t *testing.T) {
		child := &p3709OwnedRowReleaseAfterCloseIterator{}
		iterator := &expandListColumnIterator{inner: child, pendingRowOwner: child, hasPendingRow: true}
		if err := iterator.Close(); err != nil {
			t.Fatalf("Close() = %v, want successful post-child row refund", err)
		}
		if iterator.pendingRowOwner != nil || iterator.tableIteratorCleanupPending() {
			t.Fatal("ExpandListColumn retained row owner after child Close released its token")
		}
		if child.closeCalls != 1 || child.releaseCalls != 2 {
			t.Fatalf("child Close=%d row releases=%d, want 1/2", child.closeCalls, child.releaseCalls)
		}
	})
	t.Run("unpivot", func(t *testing.T) {
		child := &p3709OwnedRowReleaseAfterCloseIterator{}
		iterator := &unpivotTableIterator{inner: child, pendingRowOwner: child, hasPendingRow: true}
		if err := iterator.Close(); err == nil {
			t.Fatal("first Close() = nil, want the injected row-refund failure")
		}
		if iterator.pendingRowOwner == nil || child.closeCalls != 1 || child.releaseCalls != 1 {
			t.Fatalf("first Close owner=%v child Close=%d row releases=%d, want retained/1/1", iterator.pendingRowOwner, child.closeCalls, child.releaseCalls)
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("retry Close() = %v, want successful post-child row refund", err)
		}
		if iterator.pendingRowOwner != nil || iterator.tableIteratorCleanupPending() {
			t.Fatal("Unpivot retained row owner after child Close released its token")
		}
		if child.closeCalls != 1 || child.releaseCalls != 2 {
			t.Fatalf("child Close=%d row releases=%d, want 1/2", child.closeCalls, child.releaseCalls)
		}
	})
}


type p3710CleanupOnlyEOFIterator struct {
	pending bool
	closeCalls int
}
func (it *p3710CleanupOnlyEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, joinCleanupOnlyError{err: errors.New("injected EOF cleanup boundary")}
}
func (it *p3710CleanupOnlyEOFIterator) Close() error {
	it.closeCalls++
	it.pending = false
	return nil
}
func (it *p3710CleanupOnlyEOFIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestCombineCleanupOnlyEOFAdvancesToNextInput(t *testing.T) {
	var source *p3710CleanupOnlyEOFIterator
	first, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		source = &p3710CleanupOnlyEOFIterator{pending: true}
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	second, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "value", Value: TextValue("second")})})
	if err != nil { t.Fatal(err) }
	combinedValue, err := tableCombine([]Value{ListValue(TableValue(first), TableValue(second))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	combined, ok := combinedValue.Table()
	if !ok { t.Fatal("Combine did not return a table") }
	iterator, err := combined.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	row, hasRow, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !hasRow { t.Fatalf("Next = (ok=%t, err=%v), want second input row", hasRow, nextErr) }
	if source == nil {
		t.Fatal("first input iterator was not opened")
	}
	if source.closeCalls != 1 || source.pending {
		t.Fatalf("first input cleanup calls=%d pending=%v, want one completed cleanup attempt",
			source.closeCalls, source.pending)
	}
	value, found := row.Field("value")
	textValue, isText := value.Text()
	if !found || !isText || textValue != "second" {
		t.Fatalf("row value=(%v, found=%t, text=%t), want text second", value, found, isText)
	}
	if _, hasRow, nextErr = iterator.Next(NewEvaluationContext()); nextErr != nil || hasRow {
		t.Fatalf("terminal Next = (ok=%t, err=%v), want clean EOF", hasRow, nextErr)
	}
}


func TestExpandUnpivotCombineTransfersRetainedWorkingSetsAcrossContexts(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(17)},
			RecordField{Name: "items", Value: ListValue(TextValue("a"), TextValue("b"))},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	constructionContext := NewEvaluationContextWithLimits(nil, 1000, 1<<20)
	expandedValue, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, constructionContext)
	if err != nil {
		t.Fatalf("ExpandListColumn: %v", err)
	}
	expanded, ok := expandedValue.Table()
	if !ok {
		t.Fatal("ExpandListColumn did not return a table")
	}
	unpivoted, err := expanded.UnpivotLazy([]string{"items"}, "attribute", "value", false)
	if err != nil {
		t.Fatalf("Unpivot: %v", err)
	}
	combinedValue, err := tableCombine([]Value{ListValue(TableValue(unpivoted), TableValue(unpivoted))}, constructionContext)
	if err != nil {
		t.Fatalf("Combine: %v", err)
	}
	combined, ok := combinedValue.Table()
	if !ok {
		t.Fatal("Combine did not return a table")
	}
	iterator, err := combined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	firstContext := NewEvaluationContext()
	if _, ok, err := invokeTableIteratorNextOwned(iterator, firstContext); err != nil || !ok {
		t.Fatalf("first-context Next: ok=%t err=%v, want first composed row", ok, err)
	}
	if err := releaseOwnedTableIteratorRow(iterator); err != nil {
		t.Fatalf("release first composed row: %v", err)
	}
	if got := firstContext.BytesConsumed(); got == 0 {
		t.Fatal("first context owns no retained Unpivot working set after first output")
	}

	secondContext := NewEvaluationContext()
	if _, ok, err := invokeTableIteratorNextOwned(iterator, secondContext); err != nil || !ok {
		t.Fatalf("second-context Next: ok=%t err=%v, want second composed row", ok, err)
	}
	if err := releaseOwnedTableIteratorRow(iterator); err != nil {
		t.Fatalf("release second composed row: %v", err)
	}
	if got := firstContext.BytesConsumed(); got != 0 {
		t.Fatalf("first context retained %d bytes after subtree handoff, want 0", got)
	}
	if got := secondContext.BytesConsumed(); got == 0 {
		t.Fatal("second context owns no retained composed iterator state after handoff")
	}
	ownersBeforeClose := p10802CompositionReservationOwners(iterator)
	firstBytesBeforeClose, secondBytesBeforeClose := firstContext.BytesConsumed(), secondContext.BytesConsumed()
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := firstContext.BytesConsumed(); got != 0 {
		t.Fatalf("first context retained %d bytes after Close, want 0", got)
	}
	if got := secondContext.BytesConsumed(); got != 0 {
		t.Fatalf("second context retained %d bytes after Close, want 0; before-Close owners=%s; after-Close owners=%s; first-context bytes=%d; second-context bytes=%d",
			got, ownersBeforeClose, p10802CompositionReservationOwners(iterator),
			firstBytesBeforeClose, secondBytesBeforeClose)
	}
	if got, want := constructionContext.BytesConsumed(), int64(len(expanded.columns)*48); got != want {
		t.Fatalf("construction context bytes=%d after iterator Close, want retained Expand schema %d", got, want)
	}
}


// p10802CompositionReservationOwners snapshots the live nested reservation
// chain for Expand -> Unpivot -> Combine before terminal cleanup detaches it.
func p10802CompositionReservationOwners(iterator TableRowIterator) string {
	var parts []string
	seenIterators := make(map[TableRowIterator]bool)
	seenTokens := make(map[*retainedByteReservation]bool)
	add := func(label string, token *retainedByteReservation) {
		if token == nil || seenTokens[token] { return }
		seenTokens[token] = true
		parts = append(parts, fmt.Sprintf("%s={bytes:%d token:%p owner:%p}", label, token.Bytes(), token, token.Context()))
	}
	var visit func(string, TableRowIterator)
	visit = func(label string, current TableRowIterator) {
		if current == nil || seenIterators[current] { return }
		seenIterators[current] = true
		switch it := current.(type) {
		case *validatingTableIterator:
			add(label+".schema", it.indexReservation)
			add(label+".pendingRow", it.pendingRowReservation)
			add(label+".publishedRow", it.publishedRowReservation)
			add(label+".returnedRow", it.returnedRowReservation)
			visit(label+".inner", it.inner)
		case *tableCombineIterator:
			visit(label+".current", it.current)
		case *unpivotTableIterator:
			if it.workingSet != nil { add(label+".workingSet", it.workingSet.reservation) }
			if it.outputWorkingSet != nil { add(label+".outputWorkingSet", it.outputWorkingSet.reservation) }
			visit(label+".inner", it.inner)
			visit(label+".pendingRowOwner", it.pendingRowOwner)
		case *expandListColumnIterator:
			if it.workingSet != nil { add(label+".workingSet", it.workingSet.reservation) }
			visit(label+".inner", it.inner)
			visit(label+".pendingRowOwner", it.pendingRowOwner)
		case *deferredTableIterator:
			visit(label+".inner", it.inner)
		case *transformTableIterator:
			if it.workingSet != nil { add(label+".workingSet", it.workingSet.reservation) }
			visit(label+".inner", it.inner)
		case *transformColumnsTableIterator:
			if it.workingSet != nil { add(label+".workingSet", it.workingSet.reservation) }
			add(label+".pendingResult", it.pendingResultReservation)
			visit(label+".inner", it.inner)
		case *sliceTableIterator:
			// Materialized slice iterators retain only a reference to the
			// owning table's rows. They do not own EvaluationContext budget
			// reservations, so classify this known leaf explicitly rather
			// than reporting it as an opaque/untracked adapter.
		default:
			// Keep opaque adapters visible in the owner trace. An empty owner
			// list must not imply that every iterator in the chain was visited.
			parts = append(parts, fmt.Sprintf("%s={untrackedIterator:%T}", label, current))
		}
	}
	visit("root", iterator)
	return fmt.Sprintf("[%s]", strings.Join(parts, " "))
}
