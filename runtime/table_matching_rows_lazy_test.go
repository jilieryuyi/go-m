package runtime

import "testing"

type matchingRowsTestIterator struct {
	rows []Value
	index int
	closeCalls int
}

func (it *matchingRowsTestIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *matchingRowsTestIterator) Close() error {
	it.closeCalls++
	return nil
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
