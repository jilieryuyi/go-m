package runtime

import (
	"testing"
)

func TestRecordTableRoundTripPreservesNestedCompositeValues(t *testing.T) {
	innerRecord, err := RecordValue(
		RecordField{Name: "label", Value: TextValue("内层")},
		RecordField{Name: "count", Value: NumberFromInt64(3)},
	)
	if err != nil { t.Fatal(err) }

	nestedList := ListValue(
		innerRecord,
		ListValue(TextValue("leaf"), NullValue()),
	)

	innerRow, err := RecordValue(
		RecordField{Name: "key", Value: TextValue("nested-table")},
		RecordField{Name: "payload", Value: nestedList},
	)
	if err != nil { t.Fatal(err) }
	innerTable, err := NewTable(
		[]TableColumn{{Name: "key"}, {Name: "payload"}},
		[]Value{innerRow},
	)
	if err != nil { t.Fatal(err) }

	original, err := RecordValue(
		RecordField{Name: "record", Value: innerRecord},
		RecordField{Name: "list", Value: nestedList},
		RecordField{Name: "table", Value: TableValue(innerTable)},
		RecordField{Name: "null", Value: NullValue()},
	)
	if err != nil { t.Fatal(err) }

	encoded, err := recordToTable([]Value{original}, NewEvaluationContext())
	if err != nil { t.Fatalf("Record.ToTable: %v", err) }
	decoded, err := recordFromTable([]Value{encoded}, NewEvaluationContext())
	if err != nil { t.Fatalf("Record.FromTable: %v", err) }

	assertField := func(record Value, name string) Value {
		t.Helper()
		value, found, fieldErr := record.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil { t.Fatalf("field %q: %v", name, fieldErr) }
		if !found { t.Fatalf("field %q missing", name) }
		return value
	}

	gotRecord := assertField(decoded, "record")
	if gotRecord.Kind() != KindRecord {
		t.Fatalf("nested record kind = %v, want record", gotRecord.Kind())
	}
	if got, want := gotRecord.String(), innerRecord.String(); got != want {
		t.Fatalf("nested record = %s, want %s", got, want)
	}

	gotList := assertField(decoded, "list")
	if gotList.Kind() != KindList {
		t.Fatalf("nested list kind = %v, want list", gotList.Kind())
	}
	first, err := gotList.ListItem(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if first.Kind() != KindRecord || first.String() != innerRecord.String() {
		t.Fatalf("nested list first item = %s, want record %s", first.String(), innerRecord.String())
	}
	second, err := gotList.ListItem(NewEvaluationContext(), 1)
	if err != nil { t.Fatal(err) }
	if second.Kind() != KindList || second.String() != `{"leaf", null}` {
		t.Fatalf("nested list second item = %s, want {\"leaf\", null}", second.String())
	}

	gotTable := assertField(decoded, "table")
	table, ok := gotTable.Table()
	if !ok || table == nil { t.Fatalf("nested table value = %v, want table", gotTable.Kind()) }
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	row, more, err := iterator.Next(NewEvaluationContext())
	if err != nil || !more { t.Fatalf("nested table first row: more=%v err=%v", more, err) }
	key, found, err := row.FieldWithContext("key", NewEvaluationContext())
	if err != nil || !found || key.String() != `"nested-table"` {
		t.Fatalf("nested table key = %v found=%v err=%v", key, found, err)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || payload.Kind() != KindList || payload.String() != nestedList.String() {
		t.Fatalf("nested table payload = %v found=%v err=%v", payload, found, err)
	}
	if _, more, err := iterator.Next(NewEvaluationContext()); err != nil || more {
		t.Fatalf("nested table end: more=%v err=%v", more, err)
	}

	if got := assertField(decoded, "null"); got.Kind() != KindNull {
		t.Fatalf("null field kind = %v, want null", got.Kind())
	}
	if got, want := decoded.String(), original.String(); got != want {
		t.Fatalf("nested round trip = %s, want %s", got, want)
	}
}

func TestRecordToTableDoesNotEagerlyTraverseNestedListValues(t *testing.T) {
	var nestedCalls int
	nested := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	nested.listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		nestedCalls++
		if index == 0 { return TextValue("deferred"), true, nil }
		return Value{}, false, nil
	}
	record, err := RecordValue(RecordField{Name: "nested", Value: nested})
	if err != nil { t.Fatal(err) }

	tableValue, err := recordToTable([]Value{record}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if nestedCalls != 0 { t.Fatalf("nested list evaluated during ToTable construction: %d calls", nestedCalls) }

	table, ok := tableValue.Table()
	if !ok { t.Fatal("ToTable result is not a table") }
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	row, more, err := iterator.Next(NewEvaluationContext())
	if err != nil || !more { t.Fatalf("outer row: more=%v err=%v", more, err) }
	if nestedCalls != 0 { t.Fatalf("nested list evaluated while reading outer row: %d calls", nestedCalls) }

	value, found, err := row.FieldWithContext("Value", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("outer Value: found=%v err=%v", found, err) }
	if value.Kind() != KindList { t.Fatalf("nested value kind = %v, want list", value.Kind()) }
	if nestedCalls != 0 { t.Fatalf("nested list evaluated while retrieving nested value: %d calls", nestedCalls) }

	first, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if first.String() != `"deferred"` { t.Fatalf("nested first item = %s", first.String()) }
	if nestedCalls != 1 { t.Fatalf("nested generator calls = %d, want 1", nestedCalls) }
	_ = iterator.Close()
}
