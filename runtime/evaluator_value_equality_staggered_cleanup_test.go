package runtime

import (
	"errors"
	"testing"
)

type completedDiagnosticEqualityCloseIterator struct {
	calls int
	closeErr error
}

func (it *completedDiagnosticEqualityCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *completedDiagnosticEqualityCloseIterator) Close() error {
	it.calls++
	return it.closeErr
}

func (it *completedDiagnosticEqualityCloseIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestValueEqualityCloseStaggeredChildRecovery(t *testing.T) {
	completedErr := errors.New("completed equality cursor reported a diagnostic")
	pendingErr := errors.New("other equality cursor cleanup is pending")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}

	completed := &completedDiagnosticEqualityCloseIterator{closeErr: completedErr}
	pending := &retryableEqualityCloseIterator{closeErr: pendingErr}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{
			leftTableIterator: completed,
			rightTableIterator: pending,
		}},
		pendingReservation: reservation,
	}

	firstErr := state.Close()
	if !errors.Is(firstErr, completedErr) || !errors.Is(firstErr, pendingErr) {
		t.Fatalf("first Close error = %v, want both independent diagnostics", firstErr)
	}
	if completed.calls != 1 || pending.calls != 1 || !pending.pending {
		t.Fatalf("first close states: completed calls=%d, pending=(%d,%t)", completed.calls, pending.calls, pending.pending)
	}
	if len(state.pending) != 1 || state.pending[0].leftTableIterator != nil || state.pending[0].rightTableIterator == nil {
		t.Fatal("first Close did not detach only the completed child")
	}
	if state.pendingReservation != reservation || ctx.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatal("first Close released the frame reservation while child cleanup remained pending")
	}

	if err := state.Close(); err != nil {
		t.Fatalf("second Close = %v, want successful pending-child recovery", err)
	}
	if completed.calls != 1 || pending.calls != 2 || pending.pending {
		t.Fatalf("second close replayed completed work or failed to retry pending work: completed=%d pending=(%d,%t)",
			completed.calls, pending.calls, pending.pending)
	}
	if len(state.pending) != 0 || state.pendingReservation != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered state: frames=%d reservation=%v bytes=%d, want fully released",
			len(state.pending), state.pendingReservation, ctx.BytesConsumed())
	}

	if err := state.Close(); err != nil {
		t.Fatalf("third idempotent Close = %v", err)
	}
	if completed.calls != 1 || pending.calls != 2 {
		t.Fatalf("third Close replayed child cleanup: completed=%d pending=%d", completed.calls, pending.calls)
	}
}
