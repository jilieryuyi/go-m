package runtime

import "testing"

func TestReverseRowsLazyDefersScanUntilConsumption(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	inner := &matchingRowsTestIterator{rows: rows}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.ReverseRowsLazy()
	if err != nil { t.Fatal(err) }
	if factoryCalls != 0 { t.Fatalf("source opened during construction: %d", factoryCalls) }

	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	if inner.index != 0 { t.Fatalf("source consumed before Next: %d", inner.index) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first reversed row: ok=%t err=%v", ok, err) }
	if inner.index != len(rows) { t.Fatalf("blocking reverse consumed %d rows; want %d", inner.index, len(rows)) }
	value, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("id lookup: found=%t err=%v", found, err) }
	number, valid := value.Number()
	if !valid || number.RatString() != "3" { t.Fatalf("first reversed id = %v; want 3", value) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if inner.closeCalls != 1 { t.Fatalf("close calls = %d; want 1", inner.closeCalls) }
}

func TestReverseRowsLazyPreservesSchemaAndPlan(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "optional", Optional: true}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil { t.Fatal(err) }
	result, err := source.ReverseRowsLazy()
	if err != nil { t.Fatal(err) }
	if result.Plan().Operation != "ReverseRows" { t.Fatalf("plan operation = %q", result.Plan().Operation) }
	columns := result.Columns()
	if len(columns) != 2 || !columns[1].Optional { t.Fatalf("schema metadata lost: %#v", columns) }
}
