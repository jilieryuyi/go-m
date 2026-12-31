package runtime

import "testing"

func TestSelectColumnsRetainsImmutableInputPayloadWithoutDeepClone(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	input := TableValue(source)
	result, err := tableSelectColumns([]Value{input, ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if result.Kind() != KindTable || result.table == nil { t.Fatal("SelectColumns did not return a valid table") }
	if len(result.table.planSources) != 1 || result.table.planSources[0] != input.table {
		t.Fatal("SelectColumns detached or deep-cloned its immutable input payload")
	}
}

func TestRemoveRowsRetainsImmutableInputPayloadWithoutDeepClone(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	input := TableValue(source)
	result, err := tableRemoveRows([]Value{input, NumberFromInt64(0), NumberFromInt64(1)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if result.Kind() != KindTable || result.table == nil { t.Fatal("RemoveRows did not return a valid table") }
	if len(result.table.planSources) != 1 || result.table.planSources[0] != input.table {
		t.Fatal("RemoveRows detached or deep-cloned its immutable input payload")
	}
}
