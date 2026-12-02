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
	if inner.index != 4 { t.Fatalf("source rows consumed = %d; want 4", inner.index) }
	value, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("id lookup: found=%t err=%v", found, err) }
	number, valid := value.Number()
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

func TestRemoveRowsEagerCompatibilityAndValidation(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	if _, err := source.RemoveRows(NewEvaluationContext(), -1, 1); err == nil { t.Fatal("negative offset accepted") }
	if _, err := source.RemoveRows(NewEvaluationContext(), 0, -1); err == nil { t.Fatal("negative count accepted") }
	result, err := source.RemoveRows(NewEvaluationContext(), 1, 1)
	if err != nil { t.Fatal(err) }
	if result.RowCount() != 1 || result.Plan().Operation != "RemoveRows" { t.Fatalf("eager compatibility result: rows=%d plan=%s", result.RowCount(), result.Plan().Operation) }
}
