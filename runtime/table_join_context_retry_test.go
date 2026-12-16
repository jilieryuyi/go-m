package runtime

import (
	"context"
	"errors"
	"testing"
)

// A completed build snapshot and the published index transfer to the retrying
// EvaluationContext, while Close releases all join-owned reservations on retry.
func TestStreamJoinRetryAcrossContextsPreservesReservationOwners(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	// One-column materialization requires 88 bytes. The 100-byte budget
	// admits that snapshot but cannot also admit the 64-byte hash index.
	first := NewEvaluationContextWithLimits(nil, 100, 100)
	_, ok, got := iterator.Next(first)
	if ok || got == nil {
		t.Fatalf("first Next = (ok=%v, err=%v); want transient index-budget error", ok, got)
	}
	if !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("first Next error = %v; want ErrEvaluationByteLimit", got)
	}
	if consumed := first.BytesConsumed(); consumed != 88 {
		t.Fatalf("first context retained bytes = %d; want completed 88-byte snapshot", consumed)
	}

	retry := NewEvaluationContextWithLimits(nil, 100, 4096)
	row, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v); want joined row", ok, err)
	}
	id, found, fieldErr := row.FieldWithContext("id", retry)
	if fieldErr != nil || !found || id.String() != "1" {
		t.Fatalf("retry joined id = (%v, found=%t, err=%v); want 1", id, found, fieldErr)
	}
	if consumed := first.BytesConsumed(); consumed != 0 {
		t.Fatalf("first context bytes after retry = %d; snapshot must transfer to retry context", consumed)
	}
	stream := streamJoinIteratorForTest(t, iterator)
	if stream.materializedRightReservation == nil || stream.materializedRightReservation.Context() != retry {
		t.Fatal("retry context did not receive the retained build snapshot reservation")
	}
	if stream.indexReservation == nil || stream.indexReservation.Context() != retry {
		t.Fatal("retry context did not receive the published index reservation")
	}
	if consumed := retry.BytesConsumed(); consumed <= 88 {
		t.Fatalf("retry context retained %d bytes; want snapshot plus published index", consumed)
	}

	requireJoinCloseRefund(t, retry, iterator)
	if consumed := first.BytesConsumed(); consumed != 0 {
		t.Fatalf("first context bytes after Close = %d; want 0", consumed)
	}
}

// A build-key thunk may cancel the consumer and still return a value. The
// post-evaluation cancellation check must roll back the unpublished index,
// while preserving the completed build snapshot for a fresh-context retry.
func TestStreamJoinCancellationAfterBuildKeyEvaluationRollsBackIndex(t *testing.T) {
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 {
				cancel()
			}
			return NumberFromInt64(1), nil
		})},
	})
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows:    []Value{rightRow},
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	first := NewEvaluationContextWithLimits(cancelContext, 4096, 4096)
	if _, ok, got := iterator.Next(first); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want context cancellation", ok, got)
	}
	if got := first.BytesConsumed(); got != 88 {
		t.Fatalf("first context retained bytes = %d, want only 88-byte build snapshot", got)
	}

	retry := NewEvaluationContextWithLimits(nil, 4096, 4096)
	row, ok, got := iterator.Next(retry)
	if got != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want joined row", ok, got)
	}
	if keyCalls != 1 {
		t.Fatalf("lazy build-key evaluations = %d, want one memoized evaluation", keyCalls)
	}
	stream := streamJoinIteratorForTest(t, iterator)
	if stream.materializedRightReservation == nil || stream.materializedRightReservation.Context() != retry {
		t.Fatal("retry context did not receive the build snapshot reservation")
	}
	if stream.indexReservation == nil || stream.indexReservation.Context() != retry {
		t.Fatal("retry context did not receive the published index reservation")
	}
	if got := retry.BytesConsumed(); got == 0 {
		t.Fatal("successful retry did not retain the published index reservation")
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("first context bytes after retry = %d, want 0 after snapshot transfer", got)
	}
	id, found, fieldErr := row.FieldWithContext("id", retry)
	if fieldErr != nil || !found || id.String() != "1" {
		t.Fatalf("retry joined id = (%v, found=%t, err=%v), want 1", id, found, fieldErr)
	}

	requireJoinCloseRefund(t, retry, iterator)
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("first context bytes after Close = %d, want 0", got)
	}
}

// If a caller abandons a Join after transient cancellation instead of
// retrying it, explicit Close must still refund the completed build snapshot.
// Repeated Close remains harmless and must not refund the same owner twice.
func TestStreamJoinCloseAfterTransientCancellationRefundsSnapshot(t *testing.T) {
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	keyCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			cancel()
			return NumberFromInt64(1), nil
		})},
	})
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows:    []Value{rightRow},
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	owner := NewEvaluationContextWithLimits(cancelContext, 4096, 4096)
	if _, ok, got := iterator.Next(owner); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("Next = (ok=%v, err=%v), want context cancellation", ok, got)
	}
	if got := owner.BytesConsumed(); got != 88 {
		t.Fatalf("snapshot owner bytes after cancellation = %d, want 88 retained for retry", got)
	}
	if keyCalls != 1 {
		t.Fatalf("key thunk calls=%d, want 1", keyCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close abandoned canceled Join: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("snapshot owner bytes after explicit Close = %d, want 0", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("snapshot owner bytes after repeated Close = %d, want 0", got)
	}
	if keyCalls != 1 {
		t.Fatalf("key thunk calls after cleanup = %d, want still 1", keyCalls)
	}
}

// EOF is a terminal lifecycle boundary. Repeated Next calls after exhaustion
// must not recreate reservations or repeat source work.
func TestStreamJoinRepeatedEOFDoesNotReopenResources(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	owner := NewEvaluationContextWithLimits(nil, 4096, 4096)
	for attempt := 1; attempt <= 3; attempt++ {
		if _, ok, got := iterator.Next(owner); got != nil || ok {
			t.Fatalf("Next attempt %d = (ok=%v, err=%v), want stable EOF", attempt, ok, got)
		}
		if got := owner.BytesConsumed(); got != 0 {
			t.Fatalf("context bytes after EOF attempt %d = %d, want 0", attempt, got)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after repeated EOF: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after Close = %d, want 0", got)
	}
}

// Cancellation on the probe side happens after the build snapshot and hash
// index have both been published. If the caller abandons the retryable Join,
// explicit Close must refund both reservations to their original context.
func TestStreamJoinCloseAfterProbeCancellationRefundsSnapshotAndIndex(t *testing.T) {
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftKeyCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			leftKeyCalls++
			cancel()
			return NumberFromInt64(1), nil
		})},
	})
	left := &Table{
		columns: []TableColumn{{Name: "id"}},
		rows:    []Value{leftRow},
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	owner := NewEvaluationContextWithLimits(cancelContext, 4096, 4096)
	if _, ok, got := iterator.Next(owner); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("Next = (ok=%v, err=%v), want probe-side cancellation", ok, got)
	}
	charged := owner.BytesConsumed()
	if charged <= 88 {
		t.Fatalf("context retained bytes after probe cancellation = %d, want snapshot plus published index", charged)
	}
	if leftKeyCalls != 1 {
		t.Fatalf("left key evaluations=%d, want 1", leftKeyCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close abandoned probe-canceled Join: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after Close = %d, want 0 (before Close %d)", got, charged)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after repeated Close = %d, want 0", got)
	}
	if leftKeyCalls != 1 {
		t.Fatalf("left key evaluations after cleanup = %d, want still 1", leftKeyCalls)
	}
}
