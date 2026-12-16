package runtime

import (
	"context"
	"errors"
	"testing"
)

// RightAnti uses the same right-side cursor as RightSemi, but emits only
// build rows that were never matched. A canceled probe EOF must be durable,
// and already-matched rows must be skipped exactly once on retry.
func TestStreamRightAntiRetriesTailAfterCanceledProbeEOF(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	rightRows := []Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "tag", Value: TextValue("matched")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(2)},
			RecordField{Name: "tag", Value: TextValue("anti-1")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(3)},
			RecordField{Name: "tag", Value: TextValue("anti-2")},
		),
	}
	source := &cancelAtEOFJoinIterator{cancel: cancel}
	iterator := &streamJoinIterator{
		left:        source,
		kind:        JoinKindRightAnti,
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "tag"}},
			rows:    rightRows,
		},
		trackRight:   true,
		rightMatched: []bool{true, false, false},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation after probe EOF", ok, err)
	}
	if !iterator.leftDone || iterator.rightTailIndex != 0 {
		t.Fatalf("canceled EOF checkpoint: leftDone=%t tailIndex=%d, want true/0",
			iterator.leftDone, iterator.rightTailIndex)
	}
	if source.index != 0 {
		t.Fatalf("probe source index = %d, want 0 for empty source", source.index)
	}

	for i, want := range []string{"anti-1", "anti-2"} {
		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil || !ok {
			t.Fatalf("tail row %d = (ok=%t, err=%v), want unmatched right row", i, ok, err)
		}
		tag, found, fieldErr := row.FieldWithContext("tag", NewEvaluationContext())
		if tagText, ok := tag.Text(); fieldErr != nil || !found || !ok || tagText != want {
			t.Fatalf("tail row %d tag = (%v, found=%t, err=%v), want %q",
				i, tag, found, fieldErr, want)
		}
		if iterator.rightTailIndex != i+2 {
			t.Fatalf("tail cursor after row %d = %d, want %d", i, iterator.rightTailIndex, i+2)
		}
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
