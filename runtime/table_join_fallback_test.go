package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestJoinLazySemanticFallbackDoesNotAllocateCandidateIndexes(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))})
	rightRows := []Value{
		mustRecord(t, RecordField{Name: "key2", Value: ListValue(NumberFromInt64(1))}, RecordField{Name: "value", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key2", Value: ListValue(NumberFromInt64(1))}, RecordField{Name: "value", Value: TextValue("second")}),
		mustRecord(t, RecordField{Name: "key2", Value: ListValue(NumberFromInt64(2))}, RecordField{Name: "value", Value: TextValue("miss")}),
	}
	right, err := TableFromRecords(rightRows)
	if err != nil {
		t.Fatal(err)
	}
	left := &sliceTableIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: left, right: right,
		leftKeys: []string{"key"}, rightKeys: []string{"key2"},
		kind:        JoinKindInner,
		leftColumns: []TableColumn{{Name: "key"}},
	}
	ctx := NewEvaluationContext()
	first, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("first result: ok=%v err=%v", ok, err)
	}
	if !iterator.hashable {
		t.Fatal("composite key disabled scalar hash index")
	}
	if len(iterator.candidates) != len(iterator.fallbackRows) {
		t.Fatal("semantic fallback did not use the dedicated composite index")
	}
	value, _ := first.Field("value")
	if got, _ := value.Text(); got != "first" {
		t.Fatalf("first match = %s", value)
	}
	second, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("second result: ok=%v err=%v", ok, err)
	}
	value, _ = second.Field("value")
	if got, _ := value.Text(); got != "second" {
		t.Fatalf("second match = %s", value)
	}
	if _, ok, err := iterator.Next(ctx); err != nil || ok {
		t.Fatalf("end: ok=%v err=%v", ok, err)
	}
}

func TestJoinLazyMixedScalarAndCompositeKeysKeepHashIndex(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "tag"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "tag", Value: TextValue("scalar")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}, RecordField{Name: "tag", Value: TextValue("composite")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "tag", Value: TextValue("scalar-2")}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "other"}, {Name: "value"}},
		joinTestNumberRow(t, RecordField{Name: "other", Value: NumberFromInt64(1)}, RecordField{Name: "value", Value: TextValue("one")}),
		joinTestNumberRow(t, RecordField{Name: "other", Value: ListValue(NumberFromInt64(1))}, RecordField{Name: "value", Value: TextValue("list-one")}),
		joinTestNumberRow(t, RecordField{Name: "other", Value: NumberFromInt64(2)}, RecordField{Name: "value", Value: TextValue("two")}),
	)
	joined, err := left.JoinLazy(right, []string{"key"}, []string{"other"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	result, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 3 {
		t.Fatalf("joined rows=%d want 3", result.RowCount())
	}
	want := []string{"one", "list-one", "two"}
	for i, expected := range want {
		value, _ := result.rows[i].Field("value")
		got, _ := value.Text()
		if got != expected {
			t.Fatalf("row %d value=%q want %q", i, got, expected)
		}
	}
}

func TestJoinSemanticFallbackRetainsCandidateAcrossCompositeComparisonCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	produced := 0
	leftKey := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index > 0 {
				return Value{}, false, nil
			}
			produced++
			cancel()
			return NumberFromInt64(7), true, nil
		},
	}}
	leftRow := mustRecord(t, RecordField{Name: "key", Value: leftKey})
	rightRows := []Value{
		mustRecord(t,
			RecordField{Name: "key2", Value: ListValue(NumberFromInt64(7))},
			RecordField{Name: "value", Value: TextValue("matched")},
		),
	}
	right, err := TableFromRecords(rightRows)
	if err != nil {
		t.Fatal(err)
	}
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: source, right: right,
		leftKeys: []string{"key"}, rightKeys: []string{"key2"},
		kind:        JoinKindInner,
		leftColumns: []TableColumn{{Name: "key"}},
	}

	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during fallback comparison", ok, got)
	}
	if iterator.candidateIndex != 0 || !iterator.haveLeft {
		t.Fatalf("fallback comparison committed candidate: index=%d haveLeft=%t", iterator.candidateIndex, iterator.haveLeft)
	}
	if produced != 1 || source.nextCalls != 1 {
		t.Fatalf("before retry: list producer=%d source reads=%d, want 1/1", produced, source.nextCalls)
	}

	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want joined row", ok, got)
	}
	value, found, fieldErr := row.FieldWithContext("value", NewEvaluationContext())
	if text, ok := value.Text(); fieldErr != nil || !found || !ok || text != "matched" {
		t.Fatalf("joined value = (%v, found=%t, err=%v), want matched", value, found, fieldErr)
	}
	if produced != 2 || source.nextCalls != 1 || iterator.candidateIndex != 1 {
		t.Fatalf("after retry: list producer=%d source reads=%d candidate=%d, want 2/1/1", produced, source.nextCalls, iterator.candidateIndex)
	}
	if _, ok, got := iterator.Next(NewEvaluationContext()); got != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, got)
	}
}
