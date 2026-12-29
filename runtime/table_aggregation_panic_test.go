package runtime

import (
	"strings"
	"testing"
)

func TestTableGroupAggregationPanicReturnsEvaluationError(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}),
	})
	if err != nil { t.Fatalf("source table: %v", err) }
	aggregation := TableAggregation{
		Name: "broken",
		Function: panickingTableCallback("P101907GroupAggregation", "group aggregation failure"),
	}
	_, err = source.Group(NewEvaluationContext(), []string{"team"}, []TableAggregation{aggregation}, GroupKindGlobal)
	if err == nil || !strings.Contains(err.Error(), "Table.Group aggregation panicked") {
		t.Fatalf("Group error = %v, want contained aggregation panic", err)
	}
}

func TestAggregateTableColumnAggregationPanicReturnsEvaluationError(t *testing.T) {
	nested, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})})
	if err != nil { t.Fatalf("nested table: %v", err) }
	outer, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "items", Value: TableValue(nested)})})
	if err != nil { t.Fatalf("outer table: %v", err) }
	aggregation := TableAggregation{
		Name: "broken",
		Function: panickingTableCallback("P101907NestedAggregation", "nested aggregation failure"),
	}
	_, err = outer.AggregateTableColumn(NewEvaluationContext(), "items", []TableAggregation{aggregation})
	if err == nil || !strings.Contains(err.Error(), "Table.AggregateTableColumn aggregation panicked") {
		t.Fatalf("AggregateTableColumn error = %v, want contained aggregation panic", err)
	}
}
