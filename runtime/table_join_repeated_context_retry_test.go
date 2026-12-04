package runtime

import (
	"errors"
	"testing"
)

// Repeated retries may use different contexts. A completed snapshot remains
// charged to its original owner, while every unpublished index attempt is
// rolled back to the context that attempted it. Only the successful index
// reservation is retained until Close.
func TestStreamJoinRepeatedContextRetriesKeepExactReservationOwners(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyCalls := 0
	buildFailure := errors.New("transient build key budget failure")
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 {
				return Value{}, buildFailure
			}
			return NumberFromInt64(1), nil
		})},
	})
	right, err := TableFromRecords([]Value{rightRow})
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

	snapshotOwner := NewEvaluationContextWithLimits(nil, 100, 100)
	if _, ok, got := iterator.Next(snapshotOwner); ok || !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v); want snapshot-admitted/index-rejected budget error", ok, got)
	}
	if got := snapshotOwner.BytesConsumed(); got != 88 {
		t.Fatalf("snapshot owner bytes = %d; want 88", got)
	}

	failedIndexOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, got := iterator.Next(failedIndexOwner); ok || !errors.Is(got, buildFailure) {
		t.Fatalf("second Next = (ok=%v, err=%v); want transient build-key failure", ok, got)
	}
	if got := snapshotOwner.BytesConsumed(); got != 88 {
		t.Fatalf("snapshot owner bytes after failed retry = %d; want 88", got)
	}
	if got := failedIndexOwner.BytesConsumed(); got != 0 {
		t.Fatalf("failed index owner bytes = %d; unpublished index reservation must roll back", got)
	}

	successfulIndexOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, got := iterator.Next(successfulIndexOwner); got != nil || ok {
		t.Fatalf("successful retry Next = (ok=%v, err=%v); want clean exhaustion", ok, got)
	}
	if got := snapshotOwner.BytesConsumed(); got != 88 {
		t.Fatalf("snapshot owner bytes after successful retry = %d; want 88", got)
	}
	if got := failedIndexOwner.BytesConsumed(); got != 0 {
		t.Fatalf("failed index owner bytes after later retry = %d; want 0", got)
	}
	if got := successfulIndexOwner.BytesConsumed(); got == 0 {
		t.Fatal("successful index owner has no retained index reservation")
	}
	if keyCalls != 2 {
		t.Fatalf("right key evaluations = %d; want failed attempt plus successful retry", keyCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	for name, ctx := range map[string]*EvaluationContext{
		"snapshot owner": snapshotOwner,
		"failed index owner": failedIndexOwner,
		"successful index owner": successfulIndexOwner,
	} {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("%s bytes after Close = %d; want 0", name, got)
		}
	}
}
