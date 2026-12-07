package runtime

import (
	"context"
	"errors"
	"testing"
)

// A completed build snapshot is retained across a transient index-budget
// failure. Retrying with another EvaluationContext must keep the snapshot
// charge with the first context while charging the published index to the
// retrying context. Close must release both exact owners.
func TestStreamJoinRetryAcrossContextsPreservesReservationOwners(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)}),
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
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("retry Next = (ok=%v, err=%v); want clean exhaustion", ok, err)
	}
	if consumed := first.BytesConsumed(); consumed != 88 {
		t.Fatalf("first context bytes after retry = %d; snapshot owner must remain first context", consumed)
	}
	if consumed := retry.BytesConsumed(); consumed == 0 {
		t.Fatal("retry context did not receive the published index reservation")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if consumed := first.BytesConsumed(); consumed != 0 {
		t.Fatalf("first context bytes after Close = %d; want 0", consumed)
	}
	if consumed := retry.BytesConsumed(); consumed != 0 {
		t.Fatalf("retry context bytes after Close = %d; want 0", consumed)
	}
}


// A build-key thunk may cancel the consumer and still return a value. The
// post-evaluation cancellation check must roll back the unpublished index,
// while preserving the completed build snapshot for a fresh-context retry.
func TestStreamJoinCancellationAfterBuildKeyEvaluationRollsBackIndex(t *testing.T) {
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)}),
	})
	if err != nil { t.Fatal(err) }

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
	right, err := TableFromRecords([]Value{rightRow})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }

	first := NewEvaluationContextWithLimits(cancelContext, 4096, 4096)
	if _, ok, got := iterator.Next(first); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want context cancellation", ok, got)
	}
	if got := first.BytesConsumed(); got != 88 {
		t.Fatalf("first context retained bytes = %d, want only 88-byte build snapshot", got)
	}

	retry := NewEvaluationContextWithLimits(nil, 4096, 4096)
	if _, ok, got := iterator.Next(retry); got != nil || ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want clean exhaustion", ok, got)
	}
	if keyCalls != 1 {
		t.Fatalf("lazy build-key evaluations = %d, want one memoized evaluation", keyCalls)
	}
	if got := retry.BytesConsumed(); got == 0 {
		t.Fatal("successful retry did not retain the published index reservation")
	}
	if got := first.BytesConsumed(); got != 88 {
		t.Fatalf("first context bytes after retry = %d, want retained snapshot owner charge 88", got)
	}

	if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("first context bytes after Close = %d, want 0", got)
	}
	if got := retry.BytesConsumed(); got != 0 {
		t.Fatalf("retry context bytes after Close = %d, want 0", got)
	}
}
