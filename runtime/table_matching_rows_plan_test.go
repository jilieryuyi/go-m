package runtime

import "testing"

func TestReplaceMatchingRowsEagerPreservesPlanAndSchema(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "optional", Optional: true}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil { t.Fatal(err) }
	old := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	replacement := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	result, err := source.ReplaceMatchingRows(NewEvaluationContext(), []Value{ListValue(old, replacement)}, NullValue())
	if err != nil { t.Fatal(err) }
	if result.RowCount() != 1 { t.Fatalf("result row count = %d; want 1", result.RowCount()) }
	if result.Plan().Operation != "ReplaceMatchingRows" {
		t.Fatalf("plan operation = %q; want ReplaceMatchingRows", result.Plan().Operation)
	}
	columns := result.Columns()
	if len(columns) != 2 || !columns[1].Optional {
		t.Fatalf("schema metadata lost: %#v", columns)
	}
}
