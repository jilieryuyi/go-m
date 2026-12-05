package runtime

import (
	"context"
	"errors"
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


func TestRecordTableRoundTripPreservesNestedLazyTableRetryAndReplay(t *testing.T) {
	innerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(41)},
		RecordField{Name: "label", Value: TextValue("deferred-row")},
	)
	factoryCalls := 0
	innerTable, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "label"}},
		func() (TableRowIterator, error) {
			factoryCalls++
			return &sliceTableIterator{rows: []Value{innerRow}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	original, err := RecordValue(RecordField{Name: "nested", Value: TableValue(innerTable)})
	if err != nil {
		t.Fatal(err)
	}
	outerTable, err := recordToTable([]Value{original}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Record.ToTable: %v", err)
	}
	decoded, err := recordFromTable([]Value{outerTable}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Record.FromTable: %v", err)
	}
	nestedValue, found, err := decoded.FieldWithContext("nested", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("nested table field: found=%v err=%v", found, err)
	}
	gotTable, ok := nestedValue.Table()
	if !ok || gotTable == nil {
		t.Fatalf("nested value kind = %v, want table", nestedValue.Kind())
	}
	if factoryCalls != 0 {
		t.Fatalf("nested table opened during outer conversion: %d factory calls", factoryCalls)
	}

	iterator, err := gotTable.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, more, nextErr := iterator.Next(NewEvaluationContextWithContext(cancelled)); !errors.Is(nextErr, context.Canceled) || more {
		t.Fatalf("cancelled nested read: more=%v err=%v, want context.Canceled", more, nextErr)
	}
	row, more, err := iterator.Next(NewEvaluationContext())
	if err != nil || !more {
		t.Fatalf("nested read retry: more=%v err=%v", more, err)
	}
	id, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "41" {
		t.Fatalf("nested row id=%v found=%v err=%v", id, found, err)
	}
	if _, more, err = iterator.Next(NewEvaluationContext()); err != nil || more {
		t.Fatalf("nested iterator end: more=%v err=%v", more, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}

	// A fresh traversal must obtain an independent source iterator.
	replay, err := gotTable.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, more, err := replay.Next(NewEvaluationContext()); err != nil || !more {
		t.Fatalf("nested replay: more=%v err=%v", more, err)
	}
	if err := replay.Close(); err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 2 {
		t.Fatalf("nested table factory calls = %d, want 2 independent traversals", factoryCalls)
	}
}


func TestNestedLazyTableListRetryPreservesPublishedPrefixAcrossRoundTrip(t *testing.T) {
	generator := &listGeneratorData{}
	generatorCalls := 0
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generatorCalls++
		if index == 0 && generatorCalls == 1 {
			return Value{}, false, context.Canceled
		}
		if index == 0 {
			return TextValue("recovered"), true, nil
		}
		return Value{}, false, nil
	}
	nestedList := Value{kind: KindList, listGenerator: generator}
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "payload", Value: nestedList},
	)
	tableFactoryCalls := 0
	nestedTable, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "payload"}},
		func() (TableRowIterator, error) {
			tableFactoryCalls++
			return &sliceTableIterator{rows: []Value{row}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	original, err := RecordValue(RecordField{Name: "nested", Value: TableValue(nestedTable)})
	if err != nil {
		t.Fatal(err)
	}
	outer, err := recordToTable([]Value{original}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Record.ToTable: %v", err)
	}
	decoded, err := recordFromTable([]Value{outer}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Record.FromTable: %v", err)
	}
	nestedValue, found, err := decoded.FieldWithContext("nested", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("nested table field: found=%v err=%v", found, err)
	}
	table, ok := nestedValue.Table()
	if !ok || table == nil {
		t.Fatalf("nested value kind = %v, want table", nestedValue.Kind())
	}
	if tableFactoryCalls != 0 || generatorCalls != 0 {
		t.Fatalf("outer conversion forced nested work: table factories=%d list generator=%d", tableFactoryCalls, generatorCalls)
	}

	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	nestedRow, more, err := iterator.Next(NewEvaluationContext())
	if err != nil || !more {
		t.Fatalf("nested table row: more=%v err=%v", more, err)
	}
	payload, found, err := nestedRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || payload.Kind() != KindList {
		t.Fatalf("nested payload: kind=%v found=%v err=%v", payload.Kind(), found, err)
	}
	if generatorCalls != 0 {
		t.Fatalf("retrieving nested list forced generator %d times", generatorCalls)
	}

	if _, err := payload.ListItem(NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first nested list read error = %v, want context.Canceled", err)
	}
	item, err := payload.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != `"recovered"` {
		t.Fatalf("nested list retry = (%v, %v), want recovered", item, err)
	}
	if generatorCalls != 2 {
		t.Fatalf("nested list generator calls = %d, want 2 (transient failure plus retry)", generatorCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopening the lazy table replays the row but reuses the nested list's
	// successfully memoized prefix rather than invoking its producer again.
	replay, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	replayedRow, more, err := replay.Next(NewEvaluationContext())
	if err != nil || !more {
		t.Fatalf("nested table replay: more=%v err=%v", more, err)
	}
	replayedPayload, found, err := replayedRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("replayed payload: found=%v err=%v", found, err)
	}
	replayedItem, err := replayedPayload.ListItem(NewEvaluationContext(), 0)
	if err != nil || replayedItem.String() != `"recovered"` {
		t.Fatalf("replayed nested item = (%v, %v), want recovered", replayedItem, err)
	}
	if err := replay.Close(); err != nil {
		t.Fatal(err)
	}
	if tableFactoryCalls != 2 || generatorCalls != 2 {
		t.Fatalf("replay calls: table factory=%d list generator=%d, want 2/2", tableFactoryCalls, generatorCalls)
	}
}
