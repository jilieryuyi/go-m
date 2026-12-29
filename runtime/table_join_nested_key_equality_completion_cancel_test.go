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
	stream, ok := unwrapValidatingTableIterator(iterator).(*streamJoinIterator)
	if !ok { t.Fatalf("iterator type=%T, want *streamJoinIterator", iterator) }
	if stream.pendingEquality != nil || !stream.pendingEqualityComplete || !stream.pendingEqualityResult {
		t.Fatal("completed candidate equality checkpoint was not retained across cancellation")
	}

	_, ok, err = iterator.Next(NewEvaluationContext())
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
}

// P10-3608 follow-up 23: Join's own in-flight retry handoff must move the
// nested equality checkpoint reservation as well as its probe/cache tokens.
func TestStreamJoinRetryTransfersPendingEqualityReservation(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 1024)
	destination := NewEvaluationContextWithLimits(nil, 100, 1024)
	newToken := func(bytes int64) *retainedByteReservation {
		t.Helper()
		token := newRetainedByteReservation(source)
		if err := token.Reserve(bytes); err != nil {
			t.Fatalf("Reserve(%d): %v", bytes, err)
		}
		return token
	}
	index := newToken(64)
	fallback := newToken(32)
	equality := newToken(48)
	iterator := &streamJoinIterator{
		indexReservation:                  index,
		fallbackLeftKeyValuesReservation: fallback,
		pendingEquality: &valueEqualityState{
			pendingReservation: equality,
		},
	}

	if err := iterator.transferRetainedReservations(destination); err != nil {
		t.Fatalf("Join in-flight retry handoff: %v", err)
	}
	for name, token := range map[string]*retainedByteReservation{
		"probe index":            index,
		"fallback probe cache":   fallback,
		"pending nested equality": equality,
	} {
		if token.Context() != destination {
			t.Fatalf("%s owner=%p, want retry context", name, token.Context())
		}
	}
	if source.BytesConsumed() != 0 || destination.BytesConsumed() != 144 {
		t.Fatalf("balances after retry handoff: source=%d destination=%d, want 0/144",
			source.BytesConsumed(), destination.BytesConsumed())
	}
	for name, token := range map[string]*retainedByteReservation{
		"probe index":             index,
		"fallback probe cache":    fallback,
		"pending nested equality": equality,
	} {
		if err := token.Release(); err != nil {
			t.Fatalf("release %s: %v", name, err)
		}
	}
	if source.BytesConsumed() != 0 || destination.BytesConsumed() != 0 {
		t.Fatalf("balances after cleanup: source=%d destination=%d, want 0/0",
			source.BytesConsumed(), destination.BytesConsumed())
	}
}
