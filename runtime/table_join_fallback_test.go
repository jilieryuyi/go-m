package runtime

import "testing"

func TestJoinLazySemanticFallbackDoesNotAllocateCandidateIndexes(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))})
	rightRows := []Value{
		mustRecord(t, RecordField{Name: "key2", Value: ListValue(NumberFromInt64(1))}, RecordField{Name: "value", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key2", Value: ListValue(NumberFromInt64(1))}, RecordField{Name: "value", Value: TextValue("second")}),
		mustRecord(t, RecordField{Name: "key2", Value: ListValue(NumberFromInt64(2))}, RecordField{Name: "value", Value: TextValue("miss")}),
	}
	right, err := TableFromRecords(rightRows)
	if err != nil { t.Fatal(err) }
	left := &sliceTableIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: left, right: right,
		leftKeys: []string{"key"}, rightKeys: []string{"key2"},
		kind: JoinKindInner,
		leftColumns: []TableColumn{{Name: "key"}},
	}
	ctx := NewEvaluationContext()
	first, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("first result: ok=%v err=%v", ok, err) }
	if !iterator.hashable { t.Fatal("composite key disabled scalar hash index") }
	if len(iterator.candidates) != len(iterator.fallbackRows) { t.Fatal("semantic fallback did not use the dedicated composite index") }
	value, _ := first.Field("value")
	if got, _ := value.Text(); got != "first" { t.Fatalf("first match = %s", value) }
	second, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("second result: ok=%v err=%v", ok, err) }
	value, _ = second.Field("value")
	if got, _ := value.Text(); got != "second" { t.Fatalf("second match = %s", value) }
	if _, ok, err := iterator.Next(ctx); err != nil || ok { t.Fatalf("end: ok=%v err=%v", ok, err) }
}


func TestJoinLazyMixedScalarAndCompositeKeysKeepHashIndex(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name:"key"}, {Name:"tag"}},
		joinTestNumberRow(t, RecordField{Name:"key",Value:NumberFromInt64(1)},RecordField{Name:"tag",Value:TextValue("scalar")}),
		joinTestNumberRow(t, RecordField{Name:"key",Value:ListValue(NumberFromInt64(1))},RecordField{Name:"tag",Value:TextValue("composite")}),
		joinTestNumberRow(t, RecordField{Name:"key",Value:NumberFromInt64(2)},RecordField{Name:"tag",Value:TextValue("scalar-2")}),
	)
	right := joinTestTable(t, []TableColumn{{Name:"other"}, {Name:"value"}},
		joinTestNumberRow(t, RecordField{Name:"other",Value:NumberFromInt64(1)},RecordField{Name:"value",Value:TextValue("one")}),
		joinTestNumberRow(t, RecordField{Name:"other",Value:ListValue(NumberFromInt64(1))},RecordField{Name:"value",Value:TextValue("list-one")}),
		joinTestNumberRow(t, RecordField{Name:"other",Value:NumberFromInt64(2)},RecordField{Name:"value",Value:TextValue("two")}),
	)
	joined, err := left.JoinLazy(right, []string{"key"}, []string{"other"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	result, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if result.RowCount() != 3 { t.Fatalf("joined rows=%d want 3",result.RowCount()) }
	want := []string{"one","list-one","two"}
	for i, expected := range want {
		value, _ := result.rows[i].Field("value")
		got, _ := value.Text()
		if got != expected { t.Fatalf("row %d value=%q want %q",i,got,expected) }
	}
}
