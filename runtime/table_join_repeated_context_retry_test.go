package runtime

import (
	"errors"
	"testing"
)

// Repeated retries may use different contexts. A completed snapshot transfers
// to each retrying owner, while every unpublished index attempt is rolled back
// to the context that attempted it. Only the successful index reservation is
// retained until Close.
func TestStreamJoinRepeatedContextRetriesKeepExactReservationOwners(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyCalls := 0
	buildFailure := ErrEvaluationByteLimit
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 {
				return Value{}, buildFailure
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
	if got := snapshotOwner.BytesConsumed(); got != 0 {
		t.Fatalf("snapshot owner bytes after failed retry = %d; snapshot must transfer to retry context", got)
	}
	if got := failedIndexOwner.BytesConsumed(); got != 88 {
		t.Fatalf("failed index owner bytes = %d; want transferred 88-byte snapshot only", got)
	}

	successfulIndexOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
	row, ok, got := iterator.Next(successfulIndexOwner)
	if got != nil || !ok {
		t.Fatalf("successful retry Next = (ok=%v, err=%v); want joined row", ok, got)
	}
	id, found, fieldErr := row.FieldWithContext("id", successfulIndexOwner)
	if fieldErr != nil || !found || id.String() != "1" {
		t.Fatalf("successful retry joined id = (%v, found=%t, err=%v), want 1", id, found, fieldErr)
	}
	if got := snapshotOwner.BytesConsumed(); got != 0 {
		t.Fatalf("snapshot owner bytes after successful retry = %d; want 0", got)
	}
	if got := failedIndexOwner.BytesConsumed(); got != 0 {
		t.Fatalf("failed index owner bytes after later retry = %d; want 0 after snapshot transfer", got)
	}
	stream := streamJoinIteratorForTest(t, iterator)
	if stream.materializedRightReservation == nil || stream.materializedRightReservation.Context() != successfulIndexOwner {
		t.Fatal("successful retry did not receive the build snapshot reservation")
	}
	if stream.indexReservation == nil || stream.indexReservation.Context() != successfulIndexOwner {
		t.Fatal("successful retry did not receive the published index reservation")
	}
	if got := successfulIndexOwner.BytesConsumed(); got <= 88 {
		t.Fatalf("successful index owner bytes = %d; want snapshot plus published index", got)
	}
	if keyCalls != 2 {
		t.Fatalf("right key evaluations = %d; want failed attempt plus successful retry", keyCalls)
	}

	requireJoinCloseRefund(t, successfulIndexOwner, iterator)
	for name, ctx := range map[string]*EvaluationContext{
		"snapshot owner":     snapshotOwner,
		"failed index owner": failedIndexOwner,
	} {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("%s bytes after Close = %d; want 0", name, got)
		}
	}
}
