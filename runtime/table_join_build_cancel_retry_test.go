package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStreamJoinDoesNotPublishBuildIndexWhenLazyKeyCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	keyCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			cancel()
			return NumberFromInt64(7), nil
		})},
	})
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{rightRow})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	joinedIterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	iterator, ok := joinedIterator.(*streamJoinIterator)
	if !ok {
		t.Fatalf("joined iterator type = %T, want *streamJoinIterator", joinedIterator)
	}

	first := NewEvaluationContextWithContext(host)
	if _, ok, err := joinedIterator.Next(first); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during build-key extraction", ok, err)
	}
	if iterator.initialized {
		t.Fatal("Join published its hash index in the canceled turn")
	}
	if iterator.indexReservation != nil {
		t.Fatal("Join retained a provisional index reservation after cancellation")
	}
	if len(iterator.buckets) != 0 || len(iterator.fallbackRows) != 0 {
		t.Fatalf("partial index escaped canceled initialization: buckets=%v fallback=%v",
			iterator.buckets, iterator.fallbackRows)
	}
	if iterator.materializedRight == nil || iterator.materializedRightReservation == nil {
		t.Fatal("completed build snapshot was not retained for retry")
	}
	if keyCalls != 1 {
		t.Fatalf("build key thunk calls after cancellation = %d, want 1", keyCalls)
	}

	retry := NewEvaluationContext()
	row, ok, err := joinedIterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want joined row", ok, err)
	}
	id, found, err := row.FieldWithContext("id", retry)
	if err != nil || !found || id.String() != "7" {
		t.Fatalf("joined id = (%v, found=%t, err=%v), want 7", id, found, err)
	}
	if !iterator.initialized || iterator.indexReservation == nil {
		t.Fatal("healthy retry did not publish the completed build index")
	}
	if keyCalls != 1 {
		t.Fatalf("build key thunk calls after retry = %d, want exactly 1", keyCalls)
	}
	if err := joinedIterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("snapshot owner bytes after Close = %d, want 0", got)
	}
	if got := retry.BytesConsumed(); got != 0 {
		t.Fatalf("index owner bytes after Close = %d, want 0", got)
	}
}
