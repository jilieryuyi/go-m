package runtime

import "testing"

func TestExpandOperatorsRetainInputTableWithoutDeepClone(t *testing.T) {
	nested, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("nested")}),
	})
	if err != nil { t.Fatal(err) }

	tests := []struct {
		name string
		build func() (Value, *Table, error)
	}{
		{
			name: "table",
			build: func() (Value, *Table, error) {
				source, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)})})
				if err != nil { return Value{}, nil, err }
				input := TableValue(source)
				result, err := tableExpandTableColumn([]Value{input, TextValue("nested"), ListValue(TextValue("value"))}, NewEvaluationContext())
				return result, input.table, err
			},
		},
		{
			name: "list",
			build: func() (Value, *Table, error) {
				source, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "items", Value: ListValue(TextValue("a"), TextValue("b"))})})
				if err != nil { return Value{}, nil, err }
				input := TableValue(source)
				result, err := tableExpandListColumn([]Value{input, TextValue("items")}, NewEvaluationContext())
				return result, input.table, err
			},
		},
		{
			name: "record",
			build: func() (Value, *Table, error) {
				record, err := RecordValue(RecordField{Name: "value", Value: TextValue("nested")})
				if err != nil { return Value{}, nil, err }
				source, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "record", Value: record})})
				if err != nil { return Value{}, nil, err }
				input := TableValue(source)
				result, err := tableExpandRecordColumn([]Value{input, TextValue("record"), ListValue(TextValue("value"))}, NewEvaluationContext())
				return result, input.table, err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, inputTable, err := test.build()
			if err != nil { t.Fatal(err) }
			if result.Kind() != KindTable || result.table == nil { t.Fatalf("result is not a valid table: %v", result.Kind()) }
			if len(result.table.planSources) != 1 { t.Fatalf("plan sources = %d, want 1", len(result.table.planSources)) }
			if result.table.planSources[0] != inputTable {
				t.Fatal("expand plan detached/cloned its immutable input table instead of retaining the Value payload")
			}
		})
	}
}
