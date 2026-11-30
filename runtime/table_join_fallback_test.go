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
	if iterator.hashable { t.Fatal("list key unexpectedly used hash join") }
	if iterator.candidates != nil { t.Fatal("semantic fallback allocated candidate indexes") }
	value, _ := first.Field("value")
	if got, _ := value.Text(); got != "first" { t.Fatalf("first match = %s", value) }
	second, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("second result: ok=%v err=%v", ok, err) }
	value, _ = second.Field("value")
	if got, _ := value.Text(); got != "second" { t.Fatalf("second match = %s", value) }
	if _, ok, err := iterator.Next(ctx); err != nil || ok { t.Fatalf("end: ok=%v err=%v", ok, err) }
}
