package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStreamJoinRetainsProbeRowWhenKeyExtractionCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	keyCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			cancel()
			return NumberFromInt64(7), nil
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
		leftColumns: []TableColumn{{Name: "id"}},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during probe-key extraction", ok, err)
	}
	if !iterator.haveLeft || !iterator.leftKeyPending {
		t.Fatalf("probe checkpoint lost: haveLeft=%t leftKeyPending=%t", iterator.haveLeft, iterator.leftKeyPending)
	}
	if iterator.candidates != nil || iterator.candidateIndex != 0 {
		t.Fatalf("candidate state published during canceled key extraction: candidates=%v index=%d", iterator.candidates, iterator.candidateIndex)
	}
	if keyCalls != 1 {
		t.Fatalf("key thunk calls after canceled turn = %d, want 1", keyCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want joined row", ok, err)
	}
	id, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "7" {
		t.Fatalf("joined id = (%v, found=%t, err=%v), want 7", id, found, err)
	}
	tag, found, err := row.FieldWithContext("tag", NewEvaluationContext())
	if tagText, textOK := tag.Text(); err != nil || !found || !textOK || tagText != "right" {
		t.Fatalf("joined tag = (%v, found=%t, err=%v), want right", tag, found, err)
	}
	if keyCalls != 1 {
		t.Fatalf("key thunk calls after retry = %d, want exactly 1", keyCalls)
	}
	if iterator.leftIndex != 1 || iterator.candidateIndex != 1 || !iterator.matched {
		t.Fatalf("join state after retry: leftIndex=%d candidateIndex=%d matched=%t", iterator.leftIndex, iterator.candidateIndex, iterator.matched)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
}
