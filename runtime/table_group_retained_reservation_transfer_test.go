package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestGroupLocalStreamingRetainedReservationTransfersAcrossRetry(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel}
	rightIterator := &groupRetryKeyIterator{row: nestedRow}
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil { t.Fatal(err) }
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil { t.Fatal(err) }

	firstRow := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	secondRow := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{firstRow, secondRow})
	if err != nil { t.Fatal(err) }
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	first := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation during key equality", ok, err)
	}
	inner := iterator.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	reservation := inner.retainedReservation
	if reservation == nil || reservation.Bytes() != 24 || reservation.Context() != first {
		t.Fatalf("retained reservation=%#v, want 24 bytes owned by first context", reservation)
	}
	if first.BytesConsumed() != 24 {
		t.Fatalf("first context bytes=%d, want 24", first.BytesConsumed())
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, 23)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry=(ok=%t, err=%v), want byte-limit error", ok, err)
	}
	if reservation.Context() != first || reservation.Bytes() != 24 ||
		first.BytesConsumed() != 24 || tooSmall.BytesConsumed() != 0 {
		t.Fatal("failed transfer changed retained reservation ownership or budget")
	}

	retry := NewEvaluationContext()
	if _, ok, err := iterator.Next(retry); err != nil || !ok {
		t.Fatalf("healthy retry=(ok=%t, err=%v), want grouped row", ok, err)
	}
	if reservation.Context() != retry || first.BytesConsumed() != 0 || retry.BytesConsumed() != 0 {
		t.Fatalf("after output reservation owner=%p old/new bytes=%d/%d; want retry owner and no retained input charge after completion",
			reservation.Context(), first.BytesConsumed(), retry.BytesConsumed())
	}
	if leftIterator.nextCalls != 2 || rightIterator.nextCalls != 3 {
		t.Fatalf("nested iterator Next calls left/right=%d/%d, want 2/3", leftIterator.nextCalls, rightIterator.nextCalls)
	}

	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if first.BytesConsumed() != 0 || retry.BytesConsumed() != 0 {
		t.Fatalf("charges after Close old/new=%d/%d, want 0/0", first.BytesConsumed(), retry.BytesConsumed())
	}
}
