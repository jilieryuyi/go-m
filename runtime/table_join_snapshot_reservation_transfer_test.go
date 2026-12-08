package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-988: a completed right-side snapshot is retained after a transient
// build-key failure. Its reservation must follow that snapshot when a retry
// uses a different EvaluationContext.
func TestStreamJoinBuildSnapshotReservationTransfersAcrossRetry(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	keyCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			cancel()
			return NumberFromInt64(7), nil
		})},
	})
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows: []Value{rightRow},
	}
	iterator := &streamJoinIterator{
		left: &sliceTableIterator{},
		right: right,
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		kind: JoinKindInner,
	}

	first := NewEvaluationContextWithContext(host)
	if err := iterator.initialize(first); !errors.Is(err, context.Canceled) {
		t.Fatalf("initialization error=%v, want context.Canceled", err)
	}
	reservation := iterator.materializedRightReservation
	if reservation == nil || reservation.Bytes() == 0 || reservation.Context() != first {
		t.Fatal("completed snapshot reservation was not retained by the first context")
	}
	snapshotBytes := reservation.Bytes()
	if got := first.BytesConsumed(); got != snapshotBytes {
		t.Fatalf("first context bytes=%d, want snapshot reservation %d", got, snapshotBytes)
	}
	if iterator.initialized || iterator.materializedRight == nil {
		t.Fatal("transient index failure must retain only the completed snapshot")
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, snapshotBytes-1)
	if err := iterator.initialize(tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry error=%v, want ErrEvaluationByteLimit", err)
	}
	if reservation.Context() != first || reservation.Bytes() != snapshotBytes {
		t.Fatal("failed snapshot transfer changed reservation ownership")
	}
	if first.BytesConsumed() != snapshotBytes || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("failed transfer charges old/new=%d/%d, want %d/0",
			first.BytesConsumed(), tooSmall.BytesConsumed(), snapshotBytes)
	}

	retry := NewEvaluationContext()
	if err := iterator.initialize(retry); err != nil {
		t.Fatalf("healthy retry initialization: %v", err)
	}
	if reservation.Context() != retry {
		t.Fatal("snapshot reservation did not transfer to retry context")
	}
	if first.BytesConsumed() != 0 || retry.BytesConsumed() <= snapshotBytes {
		t.Fatalf("successful transfer charges old/new=%d/%d, want 0 and snapshot plus index",
			first.BytesConsumed(), retry.BytesConsumed())
	}
	if keyCalls != 1 {
		t.Fatalf("right key evaluations=%d, want 1 (completed key must not be replayed)", keyCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if first.BytesConsumed() != 0 || retry.BytesConsumed() != 0 {
		t.Fatalf("charges after Close old/new=%d/%d, want 0/0",
			first.BytesConsumed(), retry.BytesConsumed())
	}
}
