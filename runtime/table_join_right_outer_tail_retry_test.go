package runtime

import (
	"context"
	"errors"
	"testing"
)

// RightOuter emits unmatched build rows in source order. A matched row between
// two unmatched rows must be skipped without disturbing the resumable tail
// cursor when construction of the following row is canceled.
func TestStreamRightOuterTailRetrySkipsMatchedRowsBetweenEmissions(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(1)},
		RecordField{Name: "payload", Value: TextValue("first")},
	)
	matched := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(2)},
		RecordField{Name: "payload", Value: TextValue("matched")},
	)
	payloadCalls := 0
	last := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(3), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("last"), nil
		})},
	})

	iterator := &streamJoinIterator{
		left: &countingJoinIterator{},
		kind: JoinKindRightOuter,
		leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows: []Value{first, matched, last},
		},
		trackRight: true,
		rightMatched: []bool{false, true, false},
		leftDone: true,
	}

	firstRow, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first tail row = (ok=%t, err=%v), want first unmatched row", ok, err)
	}
	firstPayload, found, err := firstRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || firstPayload.String() != "first" {
		t.Fatalf("first payload = (%v, found=%t, err=%v), want first", firstPayload, found, err)
	}
	if iterator.rightTailIndex != 1 {
		t.Fatalf("tail cursor after first emission = %d, want 1", iterator.rightTailIndex)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled tail construction = (ok=%t, err=%v), want cancellation", ok, err)
	}
	if iterator.rightTailIndex != 2 || !iterator.hasPendingOutput || payloadCalls != 1 {
		t.Fatalf("canceled checkpoint: tailIndex=%d pending=%t payloadCalls=%d, want 2/true/1",
			iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls)
	}

	retryRow, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want final unmatched row", ok, err)
	}
	retryPayload, found, err := retryRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || retryPayload.String() != "last" {
		t.Fatalf("retry payload = (%v, found=%t, err=%v), want last", retryPayload, found, err)
	}
	if iterator.rightTailIndex != 3 || iterator.hasPendingOutput || payloadCalls != 1 {
		t.Fatalf("after retry: tailIndex=%d pending=%t payloadCalls=%d, want 3/false/1",
			iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
