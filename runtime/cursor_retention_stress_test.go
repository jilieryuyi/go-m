package runtime

import (
	"sync/atomic"
	"testing"
)

type p10822TrackedRowsIterator struct {
	rows []Value
	index int
	closeCalls int
}

func (it *p10822TrackedRowsIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context != nil {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	}
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p10822TrackedRowsIterator) Close() error {
	it.closeCalls++
	it.rows = nil
	it.index = 0
	return nil
}

func (it *p10822TrackedRowsIterator) tableIteratorCleanupPending() bool { return false }

func TestListIteratorRepeatedCloseAndEOFReleaseReferences(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= 1 { return Value{}, false, nil }
		return NumberFromInt64(7), true, nil
	}
	list := Value{kind:KindList, listGenerator:generator}

	const iterations = 2048
	for i := 0; i < iterations; i++ {
		cursor, err := NewListIterator(list, NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		item, ok, err := cursor.Next()
		if err != nil || !ok || item.String() != "7" {
			t.Fatalf("iteration %d first item=(%v,%v,%v)", i, item, ok, err)
		}
		if err := cursor.Close(); err != nil { t.Fatal(err) }
		if cursor.list.IsValid() || cursor.context != nil || !cursor.closed || !cursor.exhausted {
			t.Fatalf("iteration %d Close retained references/state: list=%v context=%v closed=%v exhausted=%v", i, cursor.list.IsValid(), cursor.context != nil, cursor.closed, cursor.exhausted)
		}
		if err := cursor.Close(); err != nil { t.Fatalf("iteration %d repeated Close: %v", i, err) }

		eofCursor, err := NewListIterator(list, NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if _, ok, err := eofCursor.Next(); err != nil || !ok { t.Fatalf("iteration %d EOF cursor item=(%v,%v)", i, ok, err) }
		if _, ok, err := eofCursor.Next(); err != nil || ok { t.Fatalf("iteration %d EOF=(%v,%v)", i, ok, err) }
		if eofCursor.list.IsValid() || eofCursor.context != nil || !eofCursor.exhausted {
			t.Fatalf("iteration %d EOF retained list/context", i)
		}
	}
	// The shared source owns its memoized item; cursor cleanup must not clear it.
	if item, err := list.ListItem(NewEvaluationContext(), 0); err != nil || item.String() != "7" {
		t.Fatalf("shared list after cursor churn=(%v,%v), want cached 7", item, err)
	}
}

func TestLazyTableRepeatedCloseAndEOFReleaseIteratorState(t *testing.T) {
	row := mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(19)})
	var factories atomic.Int32
	var sources []*p10822TrackedRowsIterator
	table, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		factories.Add(1)
		source := &p10822TrackedRowsIterator{rows:[]Value{row}}
		sources = append(sources, source)
		return source, nil
	})
	if err != nil { t.Fatal(err) }

	const iterations = 1024
	for i := 0; i < iterations; i++ {
		cursor, err := table.Iterate()
		if err != nil { t.Fatal(err) }
		wrapper, ok := cursor.(*validatingTableIterator)
		if !ok { t.Fatalf("cursor type=%T, want validatingTableIterator", cursor) }
		if _, hasRow, nextErr := cursor.Next(NewEvaluationContext()); nextErr != nil || !hasRow {
			t.Fatalf("iteration %d first Next=(%v,%v)", i, hasRow, nextErr)
		}
		if err := cursor.Close(); err != nil { t.Fatalf("iteration %d Close=%v", i, err) }
		if wrapper.inner != nil || wrapper.columns != nil || wrapper.pendingRow.IsValid() || wrapper.hasPendingRow {
			t.Fatalf("iteration %d Close retained wrapper state: %+v", i, wrapper)
		}
		if sources[i].closeCalls != 1 || sources[i].rows != nil {
			t.Fatalf("iteration %d source closeCalls=%d rowsNil=%v", i, sources[i].closeCalls, sources[i].rows == nil)
		}
		if err := cursor.Close(); err != nil { t.Fatalf("iteration %d repeated Close=%v", i, err) }

		eofCursor, err := table.Iterate()
		if err != nil { t.Fatal(err) }
		eofWrapper := eofCursor.(*validatingTableIterator)
		if _, hasRow, nextErr := eofCursor.Next(NewEvaluationContext()); nextErr != nil || !hasRow { t.Fatalf("iteration %d EOF cursor first=(%v,%v)", i, hasRow, nextErr) }
		if _, hasRow, nextErr := eofCursor.Next(NewEvaluationContext()); nextErr != nil || hasRow { t.Fatalf("iteration %d EOF=(%v,%v)", i, hasRow, nextErr) }
		if eofWrapper.inner != nil || eofWrapper.columns != nil || eofWrapper.pendingRow.IsValid() {
			t.Fatalf("iteration %d EOF retained wrapper references", i)
		}
	}
	if got := factories.Load(); got != iterations*2 { t.Fatalf("factory calls=%d, want %d", got, iterations*2) }
}

func TestExpandListColumnRepeatedEarlyCloseReleasesNestedCursor(t *testing.T) {
	listGenerator := &listGeneratorData{}
	listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind:KindList, listGenerator:listGenerator}
	row := mustRecord(t, RecordField{Name:"items", Value:list})
	const iterations = 512
	for i := 0; i < iterations; i++ {
		source := &p10822TrackedRowsIterator{rows:[]Value{row}}
		iterator := &expandListColumnIterator{inner:source, column:"items", outerColumnCount:1}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
			t.Fatalf("iteration %d first Next=(%v,%v)", i, ok, err)
		}
		active := iterator.items
		if active == nil { t.Fatalf("iteration %d did not retain active list cursor", i) }
		if err := iterator.Close(); err != nil { t.Fatalf("iteration %d Close=%v", i, err) }
		if iterator.items != nil || iterator.pendingRow.IsValid() || iterator.pendingItem.IsValid() ||
			iterator.column != "" || iterator.outerColumnCount != 0 || iterator.inner != nil {
			t.Fatalf("iteration %d expansion retained state: %+v", i, iterator)
		}
		if active.list.IsValid() || active.context != nil { t.Fatalf("iteration %d nested ListIterator retained source/context", i) }
		if source.closeCalls != 1 { t.Fatalf("iteration %d source close calls=%d", i, source.closeCalls) }
	}
}
