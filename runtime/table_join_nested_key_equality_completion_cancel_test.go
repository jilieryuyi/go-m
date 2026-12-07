package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStreamJoinRetainsCompletedNestedKeyEqualityAtCancellationBoundary(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	cancelAtEOF := false
	host := newGroupEqualityBoundaryContext(&cancelAtEOF)

	leftIterator := &groupEqualityBoundaryIterator{row: nestedRow}
	rightIterator := &groupEqualityBoundaryIterator{row: nestedRow, cancelAtEOF: &cancelAtEOF}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil { t.Fatal(err) }
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil { t.Fatal(err) }

	leftRow := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	left, err := NewTable([]TableColumn{{Name: "key"}}, []Value{leftRow})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}}, []Value{rightRow})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"key"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after completed equality", ok, err)
	}
	stream, ok := iterator.(*streamJoinIterator)
	if !ok { t.Fatalf("iterator type=%T, want *streamJoinIterator", iterator) }
	if stream.pendingEquality == nil || !stream.pendingEquality.done || !stream.pendingEquality.equal {
		t.Fatal("completed nested equality checkpoint was not retained")
	}
	if stream.pendingEqualityComplete {
		t.Fatal("candidate-level completion should remain pending until the outer cancellation boundary is crossed")
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry=(ok=%t, err=%v), want joined row", ok, err)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 {
		t.Fatalf("nested iterator factories left=%d right=%d, want exactly one each", leftFactoryCalls, rightFactoryCalls)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested iterator Close calls left=%d right=%d, want exactly once", leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
	_ = row
}
