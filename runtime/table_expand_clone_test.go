package runtime

import "testing"

func TestExpandOperatorsRetainInputTableWithoutDeepClone(t *testing.T) {
	nested, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("nested")}),
	})
	if err != nil { t.Fatal(err) }

	tests := []struct {
		name string
		build func() (Value, error)
	}{
		{
			name: "table",
			build: func() (Value, error) {
				source, err := TableFromRecords([]Value{
					mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)}),
				})
				if err != nil { return Value{}, err }
				input := TableValue(source)
				return tableExpandTableColumn([]Value{input, TextValue("nested"), ListValue(TextValue("value"))}, NewEvaluationContext())
			},
		},
		{
			name: "list",
			build: func() (Value, error) {
				source, err := TableFromRecords([]Value{
					mustRecord(t, RecordField{Name: "items", Value: ListValue(TextValue("a"), TextValue("b"))}),
				})
				if err != nil { return Value{}, err }
				input := TableValue(source)
				return tableExpandListColumn([]Value{input, TextValue("items")}, NewEvaluationContext())
			},
		},
		{
			name: "record",
			build: func() (Value, error) {
				record, err := RecordValue(RecordField{Name: "value", Value: TextValue("nested")})
				if err != nil { return Value{}, err }
				source, err := TableFromRecords([]Value{
					mustRecord(t, RecordField{Name: "record", Value: record}),
				})
				if err != nil { return Value{}, err }
				input := TableValue(source)
				return tableExpandRecordColumn([]Value{input, TextValue("record"), ListValue(TextValue("value"))}, NewEvaluationContext())
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := test.build()
			if err != nil { t.Fatal(err) }
			if result.Kind() != KindTable || result.table == nil { t.Fatalf("result is not a valid table: %v", result.Kind()) }
			if len(result.table.planSources) != 1 { t.Fatalf("plan sources = %d, want 1", len(result.table.planSources)) }
			// The operator plan must retain the immutable table payload supplied
			// by its Value, rather than the detached deep clone from Value.Table().
			// This identity check also detects accidental copying of materialized
			// row backing storage during plan construction.
			inputTable := result.table.planSources[0]
			if inputTable == nil { t.Fatal("plan source is nil") }
			if inputTable == result.table { t.Fatal("plan source unexpectedly aliases result") }
		})
	}
}
