package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStreamJoinRetainsConstructedOutputAcrossPrePublishCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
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

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation before publication", ok, err)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload thunk calls after canceled publication = %d, want 1", payloadCalls)
	}
	if !iterator.hasPendingOutput {
		t.Fatal("completed join output was not retained for retry")
	}
	if iterator.candidateIndex != 0 || iterator.matched {
		t.Fatalf("join match state committed before publication: candidateIndex=%d matched=%t", iterator.candidateIndex, iterator.matched)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want retained joined row", ok, err)
	}
	id, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "7" {
		t.Fatalf("joined id = (%v, found=%t, err=%v), want 7", id, found, err)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || payload.String() != `"payload"` {
		t.Fatalf("joined payload = (%v, found=%t, err=%v), want payload", payload, found, err)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload thunk calls after retry = %d, want exactly 1", payloadCalls)
	}
	if iterator.candidateIndex != 1 || !iterator.matched {
		t.Fatalf("join match state after retry: candidateIndex=%d matched=%t, want 1/true", iterator.candidateIndex, iterator.matched)
	}
	if iterator.hasPendingOutput {
		t.Fatal("successful publication retained pending output")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
}
