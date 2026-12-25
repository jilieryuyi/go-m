package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStreamJoinDoesNotForceLazyOutputFieldsBeforePublication(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	payloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(7), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("payload"), nil
		})},
	})
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(7)},
			RecordField{Name: "tag", Value: TextValue("right")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	iterator := &streamJoinIterator{
		left:        &sliceTableIterator{rows: []Value{leftRow}},
		right:       right,
		leftKeys:    []string{"id"},
		rightKeys:   []string{"key"},
		kind:        JoinKindInner,
		leftColumns: []TableColumn{{Name: "id"}, {Name: "payload"}},
	}

	row, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%t, err=%v), want joined row without forcing lazy payload", ok, err)
	}
	if payloadCalls != 0 {
		t.Fatalf("payload thunk calls before publication = %d, want 0", payloadCalls)
	}
	if iterator.hasPendingOutput || iterator.candidateIndex != 1 || !iterator.matched {
		t.Fatalf("join publication state: pending=%t candidateIndex=%d matched=%t, want false/1/true",
			iterator.hasPendingOutput, iterator.candidateIndex, iterator.matched)
	}

	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || payload.String() != `"payload"` {
		t.Fatalf("joined payload = (%v, found=%t, err=%v), want payload", payload, found, err)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload thunk calls after field access = %d, want exactly 1", payloadCalls)
	}
	if host.Err() != context.Canceled {
		t.Fatalf("payload callback host context error = %v, want cancellation after row publication", host.Err())
	}
}
