package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestJoinFallbackProbeCacheReservationTransfersOnContextRetry(t *testing.T) {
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
	rightRow := mustRecord(t,
		RecordField{Name: "other", Value: ListValue(NumberFromInt64(7))},
		RecordField{Name: "tag", Value: TextValue("matched")},
	)
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left:        source,
		leftKeys:    []string{"key"},
		rightKeys:   []string{"other"},
		kind:        JoinKindInner,
		leftColumns: []TableColumn{{Name: "key"}},
		omitRightColumns: map[string]struct{}{"other": {}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "other"}, {Name: "tag"}},
			rows:    []Value{rightRow},
		},
		fallbackRows: []int{0},
		hashable:     true,
	}

	first := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during composite comparison", ok, err)
	}
	reservation := iterator.fallbackLeftKeyValuesReservation
	if reservation == nil || reservation.Context() != first || reservation.Bytes() == 0 {
		t.Fatalf("fallback cache reservation = %#v, want non-empty reservation owned by first context", reservation)
	}
	cacheBytes := reservation.Bytes()
	if first.BytesConsumed() != cacheBytes {
		t.Fatalf("first context bytes = %d, want cache charge %d", first.BytesConsumed(), cacheBytes)
	}

	second := NewEvaluationContext()
	row, ok, err := iterator.Next(second)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want joined row", ok, err)
	}
	if reservation.Context() != second {
		t.Fatal("fallback cache reservation was not transferred to retry context")
	}
	if first.BytesConsumed() != 0 {
		t.Fatalf("old context retained %d bytes after retry; want 0", first.BytesConsumed())
	}
	if second.BytesConsumed() < cacheBytes {
		t.Fatalf("retry context bytes = %d, want at least transferred cache charge %d",
			second.BytesConsumed(), cacheBytes)
	}
	tag, found, fieldErr := row.FieldWithContext("tag", second)
	if tagText, ok := tag.Text(); fieldErr != nil || !found || !ok || tagText != "matched" {
		t.Fatalf("joined tag = (%v, found=%t, err=%v), want matched", tag, found, fieldErr)
	}
	if produced != 2 || source.nextCalls != 1 {
		t.Fatalf("generator calls=%d probe pulls=%d, want 2/1", produced, source.nextCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if first.BytesConsumed() != 0 {
		t.Fatalf("old context bytes after Close = %d, want 0", first.BytesConsumed())
	}
	const emittedOutputBytes int64 = 24 + 2*24
	if second.BytesConsumed() != emittedOutputBytes {
		t.Fatalf("retry context bytes after Close = %d, want only emitted output %d",
			second.BytesConsumed(), emittedOutputBytes)
	}
}

func TestJoinFallbackProbeCacheFailedTransferPreservesOriginalOwner(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftKey := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index > 0 {
				return Value{}, false, nil
			}
			cancel()
			return NumberFromInt64(7), true, nil
		},
	}}
	leftRow := mustRecord(t, RecordField{Name: "key", Value: leftKey})
	rightRow := mustRecord(t, RecordField{Name: "other", Value: ListValue(NumberFromInt64(7))})
	iterator := &streamJoinIterator{
		left:     &countingJoinIterator{rows: []Value{leftRow}},
		leftKeys: []string{"key"}, rightKeys: []string{"other"},
		kind: JoinKindInner, leftColumns: []TableColumn{{Name: "key"}},
		omitRightColumns: map[string]struct{}{"other": {}},
		initialized:  true,
		rightRows:    &Table{columns: []TableColumn{{Name: "other"}}, rows: []Value{rightRow}},
		fallbackRows: []int{0}, hashable: true,
	}

	first := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	reservation := iterator.fallbackLeftKeyValuesReservation
	if reservation == nil || reservation.Bytes() <= 0 || reservation.Context() != first {
		t.Fatal("probe cache reservation was not retained by first context")
	}
	ownedBytes := reservation.Bytes()

	tooSmall := NewEvaluationContextWithLimits(nil, 100, ownedBytes-1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry = (ok=%t, err=%v), want atomic transfer rejection", ok, err)
	}
	if reservation.Context() != first || reservation.Bytes() != ownedBytes {
		t.Fatal("failed transfer changed reservation owner or amount")
	}
	if first.BytesConsumed() != ownedBytes || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("charges after rejected transfer: old=%d new=%d; want %d/0",
			first.BytesConsumed(), tooSmall.BytesConsumed(), ownedBytes)
	}

	retry := NewEvaluationContext()
	if _, ok, err := iterator.Next(retry); err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want joined row", ok, err)
	}
	if reservation.Context() != retry || first.BytesConsumed() != 0 {
		t.Fatal("successful retry did not transfer cache ownership")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	const outputBytes int64 = 24 + 24
	if retry.BytesConsumed() != outputBytes {
		t.Fatalf("retry bytes after Close=%d, want escaped output charge %d", retry.BytesConsumed(), outputBytes)
	}
}
