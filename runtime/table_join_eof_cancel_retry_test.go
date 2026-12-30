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

func (it *cancelOnJoinEOFIterator) tableIteratorCleanupPending() bool { return false }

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
	if left.closed != 1 {
		t.Fatalf("left source Close calls after durable EOF=%d, want exactly one", left.closed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("terminal Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if left.closed != 1 {
		t.Fatalf("left source Close calls after final join close=%d, want still exactly one", left.closed)
	}
}


type closeErrorOnJoinEOFIterator struct {
	closeErr error
	nextCalls int
	closeCalls int
}

func (it *closeErrorOnJoinEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *closeErrorOnJoinEOFIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *closeErrorOnJoinEOFIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamingJoinProbeCloseFailureAtEOFIsTerminalAndReplayed(t *testing.T) {
	closeErr := errors.New("probe close at EOF failed")
	left := &closeErrorOnJoinEOFIterator{closeErr: closeErr}
	right := &Table{
		columns: []TableColumn{{Name: "rightKey", TypeName: "text"}},
		rows: []Value{mustRecord(t, RecordField{Name: "rightKey", Value: TextValue("R")})},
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

	for attempt := 0; attempt < 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, closeErr) {
			t.Fatalf("Next #%d = (ok=%t, err=%v), want probe close error", attempt+1, ok, err)
		}
	}
	if left.nextCalls != 1 || left.closeCalls != 1 {
		t.Fatalf("probe calls Next=%d Close=%d, want exactly 1/1", left.nextCalls, left.closeCalls)
	}
	// Replaying the terminal diagnostic must not re-enter either the probe
	// source or its already-completed Close callback.
	_, ok, replayErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(replayErr, closeErr) {
		t.Fatalf("terminal Next replay=(%t,%v), want cached probe close error", ok, replayErr)
	}
	if left.nextCalls != 1 || left.closeCalls != 1 {
		t.Fatalf("terminal replay changed probe calls Next=%d Close=%d, want 1/1", left.nextCalls, left.closeCalls)
	}
	if iterator.left != nil || !iterator.closed {
		t.Fatalf("terminal state: left=%v closed=%t, want nil/true", iterator.left, iterator.closed)
	}
}
