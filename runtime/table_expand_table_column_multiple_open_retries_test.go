package runtime

import (
	"context"
	"errors"
	"testing"
)

type p8195RetryIterator struct {
	rows       []Value
	nextCalls  int
	closeCalls int
}

func (it *p8195RetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if len(it.rows) == 0 {
		return Value{}, false, nil
	}
	row := it.rows[0]
	it.rows = it.rows[1:]
	return row, true, nil
}

func (it *p8195RetryIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p8195RetryIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnRetainsOuterRowAcrossMultipleNestedOpenRetries(t *testing.T) {
	openCalls := 0
	nestedIterator := &p8195RetryIterator{
		rows: []Value{mustRecord(t, RecordField{Name: "value", Value: TextValue("after-retries")})},
	}
	nested, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		openCalls++
		if openCalls <= 2 {
			return nil, context.Canceled
		}
		return nestedIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	outerIterator := &p8195RetryIterator{
		rows: []Value{mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(42)},
			RecordField{Name: "child", Value: TableValue(nested)},
		)},
	}
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "child"}}, func() (TableRowIterator, error) {
		return outerIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	value, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("child"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := value.Table()
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(nextErr, context.Canceled) {
			t.Fatalf("attempt %d Next = (ok=%t, err=%v), want retryable cancellation", attempt, ok, nextErr)
		}
		if outerIterator.nextCalls != 1 {
			t.Fatalf("attempt %d outer Next calls=%d, want 1", attempt, outerIterator.nextCalls)
		}
		if openCalls != attempt {
			t.Fatalf("attempt %d nested open calls=%d, want %d", attempt, openCalls, attempt)
		}
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("successful retry Next = (ok=%t, err=%v), want row", ok, err)
	}
	got, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded value found=%t err=%v", found, err)
	}
	if text, _ := got.Text(); text != "after-retries" {
		t.Fatalf("expanded value=%q, want after-retries", text)
	}
	if outerIterator.nextCalls != 1 || openCalls != 3 {
		t.Fatalf("after recovery outer Next=%d nested opens=%d, want 1 and 3", outerIterator.nextCalls, openCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if outerIterator.closeCalls != 1 || nestedIterator.closeCalls != 1 {
		t.Fatalf("close calls outer=%d nested=%d, want exactly one each", outerIterator.closeCalls, nestedIterator.closeCalls)
	}
}

func TestExpandTableColumnCloseAfterNestedOpenFailureDoesNotReopenOrLeakOuter(t *testing.T) {
	openCalls := 0
	nested, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		openCalls++
		return nil, context.Canceled
	})
	if err != nil {
		t.Fatal(err)
	}

	outerIterator := &p8195RetryIterator{
		rows: []Value{mustRecord(t, RecordField{Name: "child", Value: TableValue(nested)})},
	}
	outer, err := NewLazyTable([]TableColumn{{Name: "child"}}, func() (TableRowIterator, error) {
		return outerIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("child"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := value.Table()
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next = (ok=%t, err=%v), want retryable cancellation", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if outerIterator.closeCalls != 1 {
		t.Fatalf("outer close calls=%d, want 1", outerIterator.closeCalls)
	}
	if openCalls != 1 {
		t.Fatalf("nested open calls=%d, want 1; Close must not retry", openCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after Close = (ok=%t, err=%v), want clean closed state", ok, err)
	}
}
