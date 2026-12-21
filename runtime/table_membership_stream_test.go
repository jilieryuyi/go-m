package runtime

import (
	"errors"
	"testing"
)

type membershipTrackingIterator struct {
	rows       []Value
	index      int
	nextCalls  int
	closeCalls int
	nextErr    error
	closeErr   error
}

func (it *membershipTrackingIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextErr != nil {
		return Value{}, false, it.nextErr
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *membershipTrackingIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *membershipTrackingIterator) tableIteratorCleanupPending() bool { return false }

func TestTableContainsAnyStreamsAndStopsAtFirstMatch(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	inner := &membershipTrackingIterator{rows: rows}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	found, err := tableContainsRecords(table, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	}, NullValue(), false, NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("ContainsAny = %t, %v; want true, nil", found, err)
	}
	if inner.nextCalls != 1 {
		t.Fatalf("source Next calls = %d, want 1 (must stop on first match)", inner.nextCalls)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", inner.closeCalls)
	}
}

func TestTableContainsAllCanMatchMultipleRecordsInOneSourceRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	inner := &membershipTrackingIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	record := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	found, err := tableContainsRecords(table, []Value{record, record}, NullValue(), true, NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("ContainsAll with duplicate requested records = %t, %v; want true, nil", found, err)
	}
	if inner.nextCalls != 1 {
		t.Fatalf("source Next calls = %d, want 1", inner.nextCalls)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", inner.closeCalls)
	}
}

func TestTableContainsAllStopsWhenEveryRecordHasMatched(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	inner := &membershipTrackingIterator{rows: rows}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	found, err := tableContainsRecords(table, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}, NullValue(), true, NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("ContainsAll = %t, %v; want true, nil", found, err)
	}
	if inner.nextCalls != 2 {
		t.Fatalf("source Next calls = %d, want 2 (must stop after last requested match)", inner.nextCalls)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", inner.closeCalls)
	}
}

func TestTableMembershipPropagatesSourceAndCloseErrors(t *testing.T) {
	sourceErr := errors.New("membership source failed")
	inner := &membershipTrackingIterator{nextErr: sourceErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = tableContainsRecords(table, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	}, NullValue(), false, NewEvaluationContext())
	if !errors.Is(err, sourceErr) {
		t.Fatalf("source error = %v, want wrapped %v", err, sourceErr)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", inner.closeCalls)
	}
}

func TestTableMembershipReturnsIteratorCloseErrorAfterEarlyMatch(t *testing.T) {
	closeErr := errors.New("membership close failed")
	inner := &membershipTrackingIterator{
		rows: []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
		closeErr: closeErr,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	found, err := tableContainsRecords(table, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	}, NullValue(), false, NewEvaluationContext())
	if !found || !errors.Is(err, closeErr) {
		t.Fatalf("ContainsAny = %t, %v; want true and close error %v", found, err, closeErr)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", inner.closeCalls)
	}
}
