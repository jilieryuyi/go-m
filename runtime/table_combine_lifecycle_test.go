package runtime

import (
	"errors"
	"testing"
	"strings"
)

type combineLifecycleIterator struct {
	rows []Value
	index int
	readErr error
	closeErr error
	closeCalls int
}

func (it *combineLifecycleIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.readErr != nil { return Value{}, false, it.readErr }
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *combineLifecycleIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *combineLifecycleIterator) tableIteratorCleanupPending() bool { return false }

func combineLifecycleTable(t *testing.T, iterator *combineLifecycleIterator) *Table {
	t.Helper()
	table, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	return table
}

func TestTableCombineReplaysInputCloseFailureAtEOF(t *testing.T) {
	closeErr := errors.New("combine input close failed")
	source := &combineLifecycleIterator{closeErr:closeErr}
	value, err := tableCombine([]Value{ListValue(TableValue(combineLifecycleTable(t, source)))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	for i:=0; i<2; i++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(nextErr, closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want replayed close error", i+1, ok, nextErr)
		}
	}
	if source.closeCalls != 1 { t.Fatalf("source close calls=%d, want 1", source.closeCalls) }
}

func TestTableCombineAggregatesReadAndInputCloseFailures(t *testing.T) {
	readErr := errors.New("combine input read failed")
	closeErr := errors.New("combine input cleanup failed")
	source := &combineLifecycleIterator{readErr:readErr, closeErr:closeErr}
	value, err := tableCombine([]Value{ListValue(TableValue(combineLifecycleTable(t, source)))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	for i:=0; i<2; i++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(nextErr, readErr) || !errors.Is(nextErr, closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want both terminal causes", i+1, ok, nextErr)
		}
	}
	if source.closeCalls != 1 { t.Fatalf("source close calls=%d, want 1", source.closeCalls) }
}

func TestTableCombineExplicitCloseReleasesAndReplaysFailure(t *testing.T) {
	closeErr := errors.New("combine explicit close failed")
	source := &combineLifecycleIterator{closeErr:closeErr}
	value, err := tableCombine([]Value{ListValue(TableValue(combineLifecycleTable(t, source)))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	// Combine is lazy: Close before the first Next must not open any input.
	// Install the already-open child here to exercise explicit child cleanup
	// without changing that lazy-open contract.
	combined := tableIteratorUnder(iterator).(*tableCombineIterator)
	combined.current = source
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close() = %v, want close failure", err)
	}
	for i:=0; i<2; i++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(nextErr, closeErr) {
			t.Fatalf("Next after Close #%d = (ok=%v, err=%v), want close failure", i+1, ok, nextErr)
		}
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("repeated Close() = %v, want close failure", err)
	}
	if source.closeCalls != 1 { t.Fatalf("source close calls=%d, want 1", source.closeCalls) }
}


func TestTableCombineStopsBeforeOpeningNextInputWhenClosePanics(t *testing.T) {
	first := &p10806PanicCloseIterator{}
	secondFactoryCalls := 0
	firstTable, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return first, nil
	})
	if err != nil { t.Fatal(err) }
	secondTable, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		secondFactoryCalls++
		return &combineLifecycleIterator{}, nil
	})
	if err != nil { t.Fatal(err) }

	value, err := tableCombine([]Value{ListValue(TableValue(firstTable), TableValue(secondTable))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	combined, _ := value.Table()
	iterator, err := combined.Iterate()
	if err != nil { t.Fatal(err) }

	for attempt := 0; attempt < 2; attempt++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || nextErr == nil || !strings.Contains(nextErr.Error(), "Table.Combine input 0 close") ||
			!strings.Contains(nextErr.Error(), "upstream cleanup panic") {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want cached input-0 cleanup panic", attempt+1, ok, nextErr)
		}
	}
	if first.closeCalls != 1 {
		t.Fatalf("first input Close calls=%d, want exactly once", first.closeCalls)
	}
	if secondFactoryCalls != 0 {
		t.Fatalf("second input factory calls=%d, want 0 after prior input cleanup failure", secondFactoryCalls)
	}
}


func TestTableCombineExplicitCloseRetainsRetryableChildOwnership(t *testing.T) {
	closeCause := errors.New("combine retryable child close")
	source := &p1988FusionRetryCloseIterator{failures: 1, cause: closeCause}
	value, err := tableCombine([]Value{ListValue(TableValue(combineLifecycleTable(t, &combineLifecycleIterator{})))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	combined := tableIteratorUnder(iterator).(*tableCombineIterator)
	combined.current = source

	firstErr := combined.Close()
	if !errors.Is(firstErr, closeCause) {
		t.Fatalf("first Close=%v, want child cleanup cause", firstErr)
	}
	if combined.current != source || !combined.tableIteratorCleanupPending() {
		t.Fatal("Combine discarded child while cleanup remained pending")
	}
	if source.calls != 1 { t.Fatalf("child Close calls=%d, want 1", source.calls) }

	if retryErr := combined.Close(); retryErr != nil {
		t.Fatalf("retry Close=%v, want successful cleanup", retryErr)
	}
	if combined.current != nil || combined.tableIteratorCleanupPending() {
		t.Fatal("Combine retained child after successful cleanup retry")
	}
	if source.calls != 2 { t.Fatalf("child Close calls after retry=%d, want 2", source.calls) }
}

func TestTableCombineEOFLeavesRetryableChildCloseToExplicitClose(t *testing.T) {
	closeCause := errors.New("combine EOF retryable child close")
	source := &p1988FusionRetryCloseIterator{failures: 1, cause: closeCause}
	value, err := tableCombine([]Value{ListValue(TableValue(combineLifecycleTable(t, &combineLifecycleIterator{})))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	combined := tableIteratorUnder(iterator).(*tableCombineIterator)
	combined.current = source

	_, ok, nextErr := combined.Next(NewEvaluationContext())
	if ok || !errors.Is(nextErr, closeCause) {
		t.Fatalf("Next=(ok=%t, err=%v), want surfaced first close attempt", ok, nextErr)
	}
	if source.calls != 1 {
		t.Fatalf("child Close calls=%d, want one attempt during Next", source.calls)
	}
	if combined.current != source || !combined.tableIteratorCleanupPending() {
		t.Fatal("EOF discarded child while cleanup remained pending")
	}
	if closeErr := combined.Close(); closeErr != nil {
		t.Fatalf("explicit Close retry=%v, want successful cleanup", closeErr)
	}
	if combined.current != nil || combined.tableIteratorCleanupPending() {
		t.Fatal("explicit Close retry did not detach completed child")
	}
	_, ok, repeatedErr := combined.Next(NewEvaluationContext())
	if ok || repeatedErr != nil {
		t.Fatalf("Next after successful cleanup=(ok=%t, err=%v), want clean EOF", ok, repeatedErr)
	}
	if source.calls != 2 { t.Fatalf("child Close calls after explicit retry=%d, want 2", source.calls) }
}


func TestNestedWrapperPropagatesTableCombinePendingCleanup(t *testing.T) {
	closeCause := errors.New("nested Combine child cleanup")
	source := &p1988FusionRetryCloseIterator{failures: 1, cause: closeCause}
	value, err := tableCombine([]Value{ListValue(TableValue(combineLifecycleTable(t, &combineLifecycleIterator{})))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	inner, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	combined := tableIteratorUnder(inner).(*tableCombineIterator)
	combined.current = source
	outer := &filterTableIterator{inner: combined}

	firstErr := outer.Close()
	if !errors.Is(firstErr, closeCause) {
		t.Fatalf("outer Close=%v, want nested Combine cleanup cause", firstErr)
	}
	if outer.inner != combined || !outer.tableIteratorCleanupPending() {
		t.Fatal("outer wrapper discarded Combine while its child cleanup remained pending")
	}
	if source.calls != 1 { t.Fatalf("leaf Close calls=%d, want 1", source.calls) }

	if retryErr := outer.Close(); retryErr != nil {
		t.Fatalf("outer retry Close=%v, want successful transitive cleanup", retryErr)
	}
	if outer.inner != nil || outer.tableIteratorCleanupPending() || combined.current != nil {
		t.Fatal("nested Combine ownership chain remained attached after cleanup")
	}
	if source.calls != 2 { t.Fatalf("leaf Close calls after retry=%d, want 2", source.calls) }
}


// P10-2025 verifies that an EOF Close failure which still owns a live child
// is not cached as a terminal diagnostic. A later Close can finish cleanup
// without leaving a stale terminalErr behind.
func TestTableCombineEOFCleanupRetryDoesNotBecomeTerminalError(t *testing.T) {
	closeCause := errors.New("combine EOF cleanup remains pending")
	source := &p1988FusionRetryCloseIterator{failures: 2, cause: closeCause}
	value, err := tableCombine([]Value{ListValue(TableValue(combineLifecycleTable(t, &combineLifecycleIterator{})))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	combined := tableIteratorUnder(iterator).(*tableCombineIterator)
	combined.current = source

	_, ok, nextErr := combined.Next(NewEvaluationContext())
	if ok || !errors.Is(nextErr, closeCause) {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want pending child cleanup", ok, nextErr)
	}
	if combined.terminalErr != nil {
		t.Fatalf("terminalErr after retryable EOF cleanup=%v, want nil", combined.terminalErr)
	}
	if combined.current != source || !combined.tableIteratorCleanupPending() {
		t.Fatal("Combine lost child ownership after retryable EOF cleanup")
	}

	if retryErr := combined.Close(); !errors.Is(retryErr, closeCause) {
		t.Fatalf("second Close=%v, want second pending cleanup failure", retryErr)
	}
	if combined.terminalErr != nil {
		t.Fatalf("terminalErr after second pending cleanup=%v, want nil", combined.terminalErr)
	}
	if combined.current != source || !combined.tableIteratorCleanupPending() {
		t.Fatal("second Close lost still-pending child ownership")
	}

	if retryErr := combined.Close(); retryErr != nil {
		t.Fatalf("third Close=%v, want successful cleanup", retryErr)
	}
	if combined.current != nil || combined.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained child ownership")
	}
	if combined.terminalErr != nil {
		t.Fatalf("terminalErr after successful cleanup=%v, want nil", combined.terminalErr)
	}
	if source.calls != 3 {
		t.Fatalf("child Close calls=%d, want 3 bounded attempts", source.calls)
	}
}


func TestTableCombineClosedNextPreservesPendingChildCleanupDiagnostic(t *testing.T) {
	closeCause := errors.New("combine pending child cleanup diagnostic")
	source := &p1988FusionRetryCloseIterator{failures: 1, cause: closeCause}
	value, err := tableCombine([]Value{ListValue(TableValue(combineLifecycleTable(t, &combineLifecycleIterator{})))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	combined := tableIteratorUnder(iterator).(*tableCombineIterator)
	combined.current = source

	if closeErr := combined.Close(); !errors.Is(closeErr, closeCause) {
		t.Fatalf("first Close=%v, want pending child cleanup cause", closeErr)
	}
	_, ok, nextErr := combined.Next(NewEvaluationContext())
	if ok || !errors.Is(nextErr, closeCause) {
		t.Fatalf("Next after pending Close=(ok=%t, err=%v), want pending child cleanup cause", ok, nextErr)
	}
	if source.calls != 1 {
		t.Fatalf("child Close calls after Next=%d, want 1 (Next must not retry cleanup)", source.calls)
	}

	if retryErr := combined.Close(); retryErr != nil {
		t.Fatalf("retry Close=%v, want successful cleanup", retryErr)
	}
	_, ok, nextErr = combined.Next(NewEvaluationContext())
	if ok || nextErr != nil {
		t.Fatalf("Next after successful cleanup retry=(ok=%t, err=%v), want clean EOF", ok, nextErr)
	}
	if source.calls != 2 {
		t.Fatalf("child Close calls after retry=%d, want 2", source.calls)
	}
}


// P10-2447 verifies that Combine releases each consumed input table as soon
// as its row iterator reaches EOF, rather than retaining every prior input
// until the combined iterator itself is closed.
func TestTableCombineReleasesConsumedInputBeforeOpeningNext(t *testing.T) {
	firstSource := &combineLifecycleIterator{}
	firstTable := combineLifecycleTable(t, firstSource)
	secondRow := mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(22)})
	secondTable, err := NewTable([]TableColumn{{Name:"id"}}, []Value{secondRow})
	if err != nil { t.Fatal(err) }

	iterator := &tableCombineIterator{
		tables: []*Table{firstTable, secondTable},
		columns: []TableColumn{{Name:"id"}},
		current: firstSource,
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next=(ok=%t, err=%v), want second input row", ok, err)
	}
	if got.String() != secondRow.String() {
		t.Fatalf("Next row=%v, want %v", got, secondRow)
	}
	if firstSource.closeCalls != 1 {
		t.Fatalf("first input Close calls=%d, want 1 before second input publication", firstSource.closeCalls)
	}
	if iterator.tables[0] != nil {
		t.Fatal("Combine retained consumed first input table after successful EOF cleanup")
	}
	if iterator.tables[1] != secondTable {
		t.Fatal("Combine unexpectedly released the active second input table")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close=%v", err)
	}
}
