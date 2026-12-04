package runtime

import (
	"context"
	"errors"
	"testing"
)

type cancelOnJoinEOFIterator struct {
	cancel context.CancelFunc
	calls int
	closed int
}
func (it *cancelOnJoinEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 {
		it.cancel()
		return Value{}, false, nil
	}
	return Value{}, false, nil
}
func (it *cancelOnJoinEOFIterator) Close() error { it.closed++; return nil }

func TestStreamingJoinRetainsProbeEOFWhenSourceCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	left := &cancelOnJoinEOFIterator{cancel: cancel}
	rightRow := mustRecord(t, RecordField{Name: "rightKey", Value: TextValue("R")})
	right := &Table{
		columns: []TableColumn{{Name: "rightKey", TypeName: "text"}},
		rows: []Value{rightRow},
	}
	iterator := &streamJoinIterator{
		left: left,
		right: right,
		kind: JoinKindRightOuter,
		leftColumns: []TableColumn{{Name: "leftKey", TypeName: "text"}},
		initialized: true,
		rightRows: right,
		trackRight: true,
		rightMatched: []bool{false},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation at probe EOF", ok, err)
	}
	if !iterator.leftDone || iterator.rightTailIndex != 0 || left.calls != 1 {
		t.Fatalf("checkpoint: leftDone=%t tailIndex=%d left calls=%d, want true/0/1",
			iterator.leftDone, iterator.rightTailIndex, left.calls)
	}
	if iterator.closed {
		t.Fatal("join closed after transient cancellation")
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want unmatched right row", ok, err)
	}
	key, found, err := row.FieldWithContext("rightKey", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("right key found=%t err=%v", found, err)
	}
	if value, _ := key.Text(); value != "R" {
		t.Fatalf("right key=%q, want R", value)
	}
	if left.calls != 1 {
		t.Fatalf("left source Next calls=%d, want exactly one EOF observation", left.calls)
	}
	if left.closed != 0 {
		t.Fatalf("left source closed before iterator close: %d", left.closed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("terminal Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if left.closed != 1 {
		t.Fatalf("left source Close calls=%d, want exactly one", left.closed)
	}
}
