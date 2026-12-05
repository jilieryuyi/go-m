package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStreamFullOuterJoinRetainsUnmatchedRightTailAcrossCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("right-tail"), nil
		})},
	})
	source := &countingJoinIterator{}
	iterator := &streamJoinIterator{
		left: source,
		kind: JoinKindFullOuter,
		leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows: []Value{rightRow},
		},
		trackRight: true,
		rightMatched: []bool{false},
	}

	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during unmatched-right output", ok, got)
	}
	if !iterator.leftDone || iterator.rightTailIndex != 0 || !iterator.hasPendingOutput {
		t.Fatalf("checkpoint: leftDone=%t tailIndex=%d pending=%t, want true/0/true",
			iterator.leftDone, iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("before retry: payload calls=%d source reads=%d, want 1/1", payloadCalls, source.nextCalls)
	}

	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want unmatched right row", ok, got)
	}
	for name, want := range map[string]string{"key": "9", "payload": "right-tail"} {
		value, found, fieldErr := row.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want {
			t.Fatalf("field %s = (%v, found=%t, err=%v), want %q", name, value, found, fieldErr, want)
		}
	}
	if iterator.rightTailIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("after retry: tailIndex=%d pending=%t, want 1/false", iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("retry repeated work: payload calls=%d source reads=%d, want 1/1", payloadCalls, source.nextCalls)
	}
	if _, ok, got := iterator.Next(NewEvaluationContext()); got != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
