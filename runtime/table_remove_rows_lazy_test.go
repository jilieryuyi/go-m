package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestRemoveRowsLazyDefersAndStreams(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}),
	}
	inner := &matchingRowsTestIterator{rows: rows}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "note", Optional: true}}, func() (TableRowIterator, error) {
		factoryCalls++
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRowsLazy(1, 2)
	if err != nil { t.Fatal(err) }
	if factoryCalls != 0 { t.Fatalf("source opened during construction: %d", factoryCalls) }
	if result.Plan().Operation != "RemoveRows" { t.Fatalf("plan operation = %q", result.Plan().Operation) }
	columns := result.Columns()
	if len(columns) != 2 || !columns[1].Optional { t.Fatalf("schema metadata lost: %#v", columns) }

	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first row: ok=%t err=%v", ok, err) }
	if inner.index != 1 { t.Fatalf("source rows consumed = %d; want 1 before returning the prefix", inner.index) }
	value, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("id lookup: found=%t err=%v", found, err) }
	number, valid := value.Number()
	if !valid || number.RatString() != "1" { t.Fatalf("preserved prefix id = %v; want 1", value) }

	row, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("row after removed window: ok=%t err=%v", ok, err) }
	if inner.index != 4 { t.Fatalf("source rows consumed = %d; want 4 after skipping rows 2 and 3", inner.index) }
	value, found, err = row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("remaining id lookup: found=%t err=%v", found, err) }
	number, valid = value.Number()
	if !valid || number.RatString() != "4" { t.Fatalf("remaining id = %v; want 4", value) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if inner.closeCalls != 1 { t.Fatalf("close calls = %d; want 1", inner.closeCalls) }
}

func TestRemoveRowsLazyZeroCountPassesThrough(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRowsLazy(0, 0)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("row: ok=%t err=%v", ok, err) }
	if got.String() != row.String() { t.Fatalf("row = %s, want %s", got, row) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
}

func TestRemoveRowsLazyOffsetBeyondEndPreservesAllRows(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source, err := NewTable([]TableColumn{{Name: "id"}}, rows)
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRowsLazy(9, 2)
	if err != nil { t.Fatal(err) }
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("materialize result: %v", err)
	}
	got := materialized.Rows()
	if len(got) != len(rows) {
		t.Fatalf("rows after out-of-range removal = %d, want %d", len(got), len(rows))
	}
	for i := range rows {
		if got[i].String() != rows[i].String() {
			t.Fatalf("row %d = %s, want %s", i, got[i], rows[i])
		}
	}
}

type removeRowsRetryIterator struct {
	rows []Value
	index int
	calls int
	failCalls map[int]bool
	closeCalls int
}

func (it *removeRowsRetryIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.failCalls[it.calls] { return Value{}, false, context.Canceled }
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *removeRowsRetryIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *removeRowsRetryIterator) tableIteratorCleanupPending() bool { return false }

func TestRemoveRowsLazyRetriesPrefixAndRemovalWindow(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	inner := &removeRowsRetryIterator{rows: rows, failCalls: map[int]bool{1: true, 3: true}}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRowsLazy(1, 1)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("prefix attempt = (ok=%v, err=%v), want transient cancellation", ok, err)
	}
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("prefix retry = (ok=%v, err=%v), want row 1", ok, err) }
	if got := first.String(); got != rows[0].String() { t.Fatalf("prefix row = %s, want %s", got, rows[0]) }

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("removal attempt = (ok=%v, err=%v), want transient cancellation", ok, err)
	}
	last, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("removal retry = (ok=%v, err=%v), want row 3", ok, err) }
	if got := last.String(); got != rows[2].String() { t.Fatalf("row after removal = %s, want %s", got, rows[2]) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF = (ok=%v, err=%v), want clean EOF", ok, err)
	}
	if inner.index != 3 { t.Fatalf("source index = %d, want 3", inner.index) }
	if inner.closeCalls != 1 { t.Fatalf("source close calls = %d, want 1", inner.closeCalls) }
}

type removeRowsCancelAfterReadIterator struct {
	rows []Value
	index int
	cancel context.CancelFunc
	cancelOnRead int
	closeCalls int
}

func (it *removeRowsCancelAfterReadIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	if it.index == it.cancelOnRead { it.cancel() }
	return row, true, nil
}

func (it *removeRowsCancelAfterReadIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *removeRowsCancelAfterReadIterator) tableIteratorCleanupPending() bool { return false }

func TestRemoveRowsLazyRetainsPrefixRowWhenSourceCancelsAfterRead(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	inner := &removeRowsCancelAfterReadIterator{rows: rows, cancel: cancel, cancelOnRead: 1}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRowsLazy(1, 1)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation with retained prefix", ok, err)
	}
	if inner.index != 1 { t.Fatalf("source index after cancellation = %d, want 1", inner.index) }

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry prefix = (ok=%v, err=%v), want row", ok, err) }
	id, found := row.Field("id")
	if !found || id.String() != "1" { t.Fatalf("retried prefix id = %v, found=%v, want 1", id, found) }
	if inner.index != 1 { t.Fatalf("retry consumed source again: index=%d, want 1", inner.index) }

	row, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("row after removal = (ok=%v, err=%v), want row 3", ok, err) }
	id, found = row.Field("id")
	if !found || id.String() != "3" { t.Fatalf("row after removal id = %v, found=%v, want 3", id, found) }
}

func TestRemoveRowsLazyCommitsDiscardedRowWhenSourceCancelsAfterRead(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	inner := &removeRowsCancelAfterReadIterator{rows: rows, cancel: cancel, cancelOnRead: 2}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRowsLazy(1, 1)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if row, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok || row.String() != rows[0].String() {
		t.Fatalf("prefix = (%v, %v, %v), want first row", row, ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("removal read = (ok=%v, err=%v), want cancellation", ok, err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || row.String() != rows[2].String() {
		t.Fatalf("retry after removal = (%v, %v, %v), want third row", row, ok, err)
	}
	if inner.index != 3 { t.Fatalf("source index = %d, want 3", inner.index) }
}

func TestRemoveRowsLazyRetainsTailRowWhenSourceCancelsAfterRead(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	inner := &removeRowsCancelAfterReadIterator{rows: rows, cancel: cancel, cancelOnRead: 3}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRowsLazy(1, 1)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if row, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok || row.String() != rows[0].String() {
		t.Fatalf("prefix = (%v, %v, %v), want first row", row, ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("tail read = (ok=%v, err=%v), want cancellation", ok, err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || row.String() != rows[2].String() {
		t.Fatalf("retry tail = (%v, %v, %v), want third row", row, ok, err)
	}
	if inner.index != 3 { t.Fatalf("source index = %d, want 3", inner.index) }
}

func TestRemoveRowsLazyDoesNotReadSourceWithPreCancelledContext(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	inner := &removeRowsCancelAfterReadIterator{rows: rows}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRowsLazy(1, 1)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if inner.index != 0 { t.Fatalf("source advanced under pre-cancelled context: %d", inner.index) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || row.String() != rows[0].String() {
		t.Fatalf("healthy retry = (%v, %v, %v), want first row", row, ok, err)
	}
}
