package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-697: RightSemi's right-side emission phase must resume after the probe
// source reaches EOF in a turn that is canceled by the source itself.
type cancelAtEOFJoinIterator struct {
	rows   []Value
	index  int
	cancel context.CancelFunc
}

func (it *cancelAtEOFJoinIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if it.index < len(it.rows) {
		row := it.rows[it.index]
		it.index++
		return row, true, nil
	}
	it.cancel()
	return Value{}, false, nil
}

func (it *cancelAtEOFJoinIterator) Close() error { return nil }

func (it *cancelAtEOFJoinIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamRightSemiRetriesRightTailAfterCanceledProbeEOF(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	left := &cancelAtEOFJoinIterator{rows: []Value{leftRow}, cancel: cancel}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(7)},
			RecordField{Name: "tag", Value: TextValue("matched")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(8)},
			RecordField{Name: "tag", Value: TextValue("unmatched")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator := &streamJoinIterator{
		left:        left,
		right:       right,
		leftKeys:    []string{"id"},
		rightKeys:   []string{"key"},
		kind:        JoinKindRightSemi,
		leftColumns: []TableColumn{{Name: "id"}},
	}

	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation after probe EOF", ok, got)
	}
	if !iterator.leftDone {
		t.Fatal("probe EOF was not retained across cancellation")
	}
	if len(iterator.rightMatched) != 2 || !iterator.rightMatched[0] || iterator.rightMatched[1] {
		t.Fatalf("right match bitmap after canceled EOF = %v; want [true false]", iterator.rightMatched)
	}

	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want matched right-side row", ok, got)
	}
	tag, found, fieldErr := row.FieldWithContext("tag", NewEvaluationContext())
	if tagText, ok := tag.Text(); fieldErr != nil || !found || !ok || tagText != "matched" {
		t.Fatalf("right tail tag = (%v, found=%t, err=%v), want matched", tag, found, fieldErr)
	}
	if iterator.rightTailIndex != 1 {
		t.Fatalf("right tail index after emission = %d, want 1", iterator.rightTailIndex)
	}
	if _, ok, got := iterator.Next(NewEvaluationContext()); got != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, got)
	}
}
