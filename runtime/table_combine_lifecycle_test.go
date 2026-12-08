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
