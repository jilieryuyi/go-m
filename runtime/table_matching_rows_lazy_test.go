package runtime

import (
	"errors"
	"testing"
)

type matchingRowsTestIterator struct {
	rows []Value
	index int
	closeCalls int
	closeErr error
}

func (it *matchingRowsTestIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *matchingRowsTestIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func TestRemoveMatchingRowsLazyDefersSourceAndStreams(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	second := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	inner := &matchingRowsTestIterator{rows: []Value{first, second}}
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return inner, nil
	})
	if err != nil { t.Fatal(err) }

	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), []Value{first}, NullValue())
	if err != nil { t.Fatal(err) }
	if factoryCalls != 0 { t.Fatalf("source factory called before consumption: %d", factoryCalls) }

	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first result row: ok=%t err=%v", ok, err) }
	value, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("result id lookup: found=%t err=%v", found, err) }
	if number, valid := value.Number(); !valid || number.RatString() != "2" {
		t.Fatalf("result id = %v; want 2", value)
	}
	if inner.index != 2 { t.Fatalf("source rows consumed = %d; want 2", inner.index) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if inner.closeCalls != 1 { t.Fatalf("source close calls = %d; want 1", inner.closeCalls) }
}

func TestReplaceMatchingRowsLazyUsesFirstMatchingRule(t *testing.T) {
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	firstReplacement := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(10)})
	secondReplacement := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(20)})
	inner := &matchingRowsTestIterator{rows: []Value{sourceRow}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }

	rules := []Value{
		ListValue(sourceRow, firstReplacement),
		ListValue(sourceRow, secondReplacement),
	}
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), rules, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("replacement row: ok=%t err=%v", ok, err) }
	value, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("replacement id lookup: found=%t err=%v", found, err) }
	if number, valid := value.Number(); !valid || number.RatString() != "10" {
		t.Fatalf("replacement id = %v; want first rule's value 10", value)
	}
	if inner.index != 1 { t.Fatalf("source rows consumed = %d; want 1", inner.index) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if inner.closeCalls != 1 { t.Fatalf("source close calls = %d; want 1", inner.closeCalls) }
}

func TestRemoveMatchingRowsLazyWithNoRulesPassesRowsThrough(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("pass-through row: ok=%t err=%v", ok, err) }
	equal, err := matchingRowEqual(got, row, []string{"id"}, NewEvaluationContext())
	if err != nil || !equal { t.Fatalf("pass-through row mismatch: equal=%t err=%v", equal, err) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
}


func TestMatchingRowsCloseIsIdempotentAndMakesNextTerminal(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	source := &matchingRowsTestIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	matching, ok := iterator.(*matchingRowsIterator)
	if !ok { t.Fatalf("iterator type=%T, want *matchingRowsIterator", iterator) }

	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", source.closeCalls) }
	if !matching.closed || matching.inner != nil || matching.rules != nil {
		t.Fatal("matching iterator retained source or rule references after Close")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next after Close=(ok=%v, err=%v), want clean terminal EOF", ok, err)
	}
}

func TestMatchingRowsCloseErrorIsReplayedWithoutReclosingSource(t *testing.T) {
	closeFailure := errors.New("matching rows source close failed")
	source := &matchingRowsTestIterator{closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }

	for i := 0; i < 2; i++ {
		if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
			t.Fatalf("Close #%d error=%v, want original close failure", i+1, closeErr)
		}
	}
	if source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls) }
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, closeFailure) {
		t.Fatalf("Next after failed Close=(ok=%v, err=%v), want cached close failure", ok, nextErr)
	}
}
