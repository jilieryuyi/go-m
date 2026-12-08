package runtime

import "testing"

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
	got := result.Rows()
	if len(got) != len(rows) {
		t.Fatalf("rows after out-of-range removal = %d, want %d", len(got), len(rows))
	}
	for i := range rows {
		if got[i].String() != rows[i].String() {
			t.Fatalf("row %d = %s, want %s", i, got[i], rows[i])
		}
	}
}
