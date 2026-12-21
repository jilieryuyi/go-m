package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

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


func TestValueEqualityCloseRecoversAcrossNestedFrames(t *testing.T) {
	firstErr := errors.New("first nested equality cursor cleanup failed")
	secondErr := errors.New("second nested equality cursor cleanup failed")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	const retainedFrames = int64(2)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes * retainedFrames); err != nil {
		t.Fatalf("reserve nested equality frames: %v", err)
	}

	first := &retryableEqualityCloseIterator{closeErr: firstErr}
	second := &retryableEqualityCloseIterator{closeErr: secondErr}
	state := &valueEqualityState{
		pending: []valueEqualityPair{
			{leftTableIterator: first},
			{rightTableIterator: second},
		},
		pendingReservation: reservation,
	}

	err := state.Close()
	if !errors.Is(err, firstErr) || !errors.Is(err, secondErr) {
		t.Fatalf("first nested Close = %v, want both frame errors", err)
	}
	if first.calls != 1 || second.calls != 1 || !first.pending || !second.pending {
		t.Fatalf("first nested close calls/states = (%d,%t), (%d,%t), want both pending",
			first.calls, first.pending, second.calls, second.pending)
	}
	if len(state.pending) != 2 || state.pendingReservation != reservation {
		t.Fatal("first nested Close discarded frames or reservation while child cleanup remained pending")
	}
	if got := ctx.BytesConsumed(); got != valueEqualityPairRetainedBytes*retainedFrames {
		t.Fatalf("bytes after first nested Close = %d, want %d", got, valueEqualityPairRetainedBytes*retainedFrames)
	}

	if err := state.Close(); err != nil {
		t.Fatalf("second nested Close = %v, want successful recovery", err)
	}
	if first.calls != 2 || second.calls != 2 || first.pending || second.pending {
		t.Fatalf("second nested close calls/states = (%d,%t), (%d,%t), want both recovered",
			first.calls, first.pending, second.calls, second.pending)
	}
	if len(state.pending) != 0 || state.pendingReservation != nil {
		t.Fatal("second nested Close retained frames or reservation after all children recovered")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after nested recovery = %d, want 0", got)
	}

	if err := state.Close(); err != nil {
		t.Fatalf("third nested Close = %v, want idempotent success", err)
	}
	if first.calls != 2 || second.calls != 2 {
		t.Fatalf("third nested Close replayed child cleanup: calls=(%d,%d)", first.calls, second.calls)
	}
}


type panickingEqualityCloseIterator struct {
	closeCalls int
	probeCalls int
}

func (it *panickingEqualityCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *panickingEqualityCloseIterator) Close() error {
	it.closeCalls++
	panic("equality cursor close panic")
}

func (it *panickingEqualityCloseIterator) tableIteratorCleanupPending() bool {
	it.probeCalls++
	return true
}

// A Close panic is a one-shot historical diagnostic. Its optional cleanup
// probe must not be called and the same callback must never be replayed.
func TestValueEqualityCloseDetachesPanickingNestedCursor(t *testing.T) {
	panicCursor := &panickingEqualityCloseIterator{}
	pendingErr := errors.New("peer equality cursor still pending")
	peer := &retryableEqualityCloseIterator{closeErr: pendingErr}
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{
			leftTableIterator: panicCursor,
			rightTableIterator: peer,
		}},
		pendingReservation: reservation,
	}

	firstErr := state.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "table iterator Close panicked: equality cursor close panic") ||
		!errors.Is(firstErr, pendingErr) {
		t.Fatalf("first Close=%v, want panic diagnostic and independent peer cleanup error", firstErr)
	}
	if panicCursor.closeCalls != 1 || panicCursor.probeCalls != 0 {
		t.Fatalf("panicking cursor calls: Close=%d probe=%d, want 1/0", panicCursor.closeCalls, panicCursor.probeCalls)
	}
	if peer.calls != 1 || !peer.pending {
		t.Fatalf("peer after first Close: calls=%d pending=%t, want 1/true", peer.calls, peer.pending)
	}
	if state.pending[0].leftTableIterator != nil || state.pending[0].rightTableIterator == nil ||
		state.pendingReservation != reservation {
		t.Fatal("first Close did not detach only the panicking cursor while retaining peer ownership")
	}

	if err := state.Close(); err != nil {
		t.Fatalf("second Close=%v, want peer cleanup retry to succeed", err)
	}
	if panicCursor.closeCalls != 1 || panicCursor.probeCalls != 0 {
		t.Fatalf("retry replayed panicking cursor: Close=%d probe=%d", panicCursor.closeCalls, panicCursor.probeCalls)
	}
	if peer.calls != 2 || peer.pending {
		t.Fatalf("peer after retry: calls=%d pending=%t, want 2/false", peer.calls, peer.pending)
	}
	if len(state.pending) != 0 || state.pendingReservation != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("cleanup retained state: frames=%d reservation=%p bytes=%d", len(state.pending), state.pendingReservation, ctx.BytesConsumed())
	}
	if err := state.Close(); err != nil {
		t.Fatalf("third Close=%v, want idempotent success", err)
	}
	if panicCursor.closeCalls != 1 || peer.calls != 2 {
		t.Fatalf("terminal Close replayed callbacks: panic=%d peer=%d", panicCursor.closeCalls, peer.calls)
	}
}


type equalityCloseWithoutCleanupProbe struct {
	closeCalls int
	firstErr   error
}

func (it *equalityCloseWithoutCleanupProbe) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *equalityCloseWithoutCleanupProbe) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.firstErr
	}
	return nil
}

// Without an explicit cleanup-state contract, a failed Close cannot prove
// resource release. Keep ownership and retry rather than silently detaching.
func TestValueEqualityCloseRetainsCursorWithoutCleanupProbe(t *testing.T) {
	firstFailure := errors.New("equality cursor close failed without cleanup probe")
	cursor := &equalityCloseWithoutCleanupProbe{firstErr: firstFailure}
	state := &valueEqualityState{pending: []valueEqualityPair{{leftTableIterator: cursor}}}

	firstErr := state.Close()
	if !errors.Is(firstErr, firstFailure) {
		t.Fatalf("first Close=%v, want original cleanup error", firstErr)
	}
	if cursor.closeCalls != 1 || len(state.pending) != 1 ||
		state.pending[0].leftTableIterator != cursor {
		t.Fatalf("first Close lost ownership: calls=%d frames=%d owner=%p", cursor.closeCalls, len(state.pending), state.pending[0].leftTableIterator)
	}

	if err := state.Close(); err != nil {
		t.Fatalf("second Close=%v, want successful retry", err)
	}
	if cursor.closeCalls != 2 || len(state.pending) != 0 {
		t.Fatalf("retry state: calls=%d frames=%d, want 2/0", cursor.closeCalls, len(state.pending))
	}
	if err := state.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
	if cursor.closeCalls != 2 {
		t.Fatalf("terminal Close replayed callback: calls=%d", cursor.closeCalls)
	}
}


// A failed reservation refund must leave the token attached even after all
// nested cursors and frames have been detached, so a later Close can retry it.
func TestValueEqualityCloseRetriesPendingReservationRelease(t *testing.T) {
	const retained = valueEqualityPairRetainedBytes
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(retained); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{}},
		pendingReservation: reservation,
	}

	// Simulate an inconsistent aggregate balance. Release must fail without
	// marking the reservation released or dropping its exact ownership token.
	if !ctx.releaseBytes(retained) {
		t.Fatal("failed to prepare aggregate balance mismatch")
	}
	firstErr := state.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "smaller than retained reservation release") {
		t.Fatalf("first Close=%v, want reservation release diagnostic", firstErr)
	}
	if state.pendingReservation != reservation || reservation.Bytes() != retained ||
		state.pending != nil {
		t.Fatalf("first Close lost reservation ownership: token=%p bytes=%d frames=%d",
			state.pendingReservation, reservation.Bytes(), len(state.pending))
	}

	// Restore the aggregate charge and retry. The original token must refund
	// exactly its own balance and become detached only after success.
	if err := ctx.consumeBytes(retained); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := state.Close(); err != nil {
		t.Fatalf("second Close=%v, want reservation recovery", err)
	}
	if state.pendingReservation != nil || reservation.Bytes() != 0 ||
		reservation.Context() != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered reservation: owner=%p bytes=%d context=%p consumed=%d",
			state.pendingReservation, reservation.Bytes(), reservation.Context(), ctx.BytesConsumed())
	}
	if err := state.Close(); err != nil {
		t.Fatalf("third Close=%v, want idempotent success", err)
	}
}


func TestValueEqualityCanceledRetryDoesNotTransferReservation(t *testing.T) {
	const retained = valueEqualityPairRetainedBytes
	ownerContext := NewEvaluationContext()
	reservation := newRetainedByteReservation(ownerContext)
	if err := reservation.Reserve(retained); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{left: NullValue(), right: NullValue()}},
		pendingReservation: reservation,
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	canceledContext := NewEvaluationContextWithLimits(host, 10, retained-1)
	if _, err := state.Next(canceledContext); !errors.Is(err, context.Canceled) {
		t.Fatalf("Next on canceled context=%v, want context.Canceled before transfer budget error", err)
	}
	if reservation.Context() != ownerContext || reservation.Bytes() != retained ||
		ownerContext.BytesConsumed() != retained || canceledContext.BytesConsumed() != 0 {
		t.Fatalf("canceled retry changed reservation ownership: owner=%p bytes=%d old=%d new=%d",
			reservation.Context(), reservation.Bytes(), ownerContext.BytesConsumed(), canceledContext.BytesConsumed())
	}
	if err := state.Close(); err != nil {
		t.Fatalf("Close after canceled retry=%v", err)
	}
	if reservation.Bytes() != 0 || ownerContext.BytesConsumed() != 0 {
		t.Fatalf("Close did not release original reservation: bytes=%d context=%d",
			reservation.Bytes(), ownerContext.BytesConsumed())
	}
}


// Terminal comparison errors remain stable while retryable cursor cleanup progresses.
func TestValueEqualityTerminalErrorSurvivesCleanupRetry(t *testing.T) {
	terminalFailure := errors.New("terminal equality comparison failure")
	cleanupFailure := errors.New("terminal equality cursor cleanup failure")
	cursor := &retryableEqualityCloseIterator{closeErr: cleanupFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: cursor}},
		done: true,
		terminalErr: terminalFailure,
	}

	_, firstErr := state.Next(NewEvaluationContext())
	if !errors.Is(firstErr, terminalFailure) || !errors.Is(firstErr, cleanupFailure) {
		t.Fatalf("first terminal Next=%v, want comparison and cleanup failures", firstErr)
	}
	firstMessage := firstErr.Error()
	if cursor.calls != 1 || !cursor.pending {
		t.Fatalf("first cleanup state: calls=%d pending=%t, want 1/true", cursor.calls, cursor.pending)
	}

	_, secondErr := state.Next(NewEvaluationContext())
	if !errors.Is(secondErr, terminalFailure) || !errors.Is(secondErr, cleanupFailure) {
		t.Fatalf("second terminal Next=%v, want both original failures", secondErr)
	}
	if secondErr.Error() != firstMessage {
		t.Fatalf("terminal error changed after successful cleanup retry: first=%q second=%q", firstMessage, secondErr)
	}
	if cursor.calls != 2 || cursor.pending || len(state.pending) != 0 {
		t.Fatalf("recovered cleanup state: calls=%d pending=%t frames=%d, want 2/false/0", cursor.calls, cursor.pending, len(state.pending))
	}

	_, thirdErr := state.Next(NewEvaluationContext())
	if thirdErr == nil || thirdErr.Error() != firstMessage || cursor.calls != 2 {
		t.Fatalf("terminal replay: err=%v calls=%d, want stable error and no callback replay", thirdErr, cursor.calls)
	}
}

type repeatedFailureEqualityCloseIterator struct {
	calls             int
	failuresRemaining int
	pending           bool
	failure           error
}

func (it *repeatedFailureEqualityCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *repeatedFailureEqualityCloseIterator) Close() error {
	it.calls++
	if it.failuresRemaining > 0 {
		it.failuresRemaining--
		it.pending = true
		return it.failure
	}
	it.pending = false
	return nil
}

func (it *repeatedFailureEqualityCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// Repeated terminal Next calls may retry cleanup, but must not accumulate
// duplicate copies of the same cleanup diagnostic in the terminal result.
func TestValueEqualityTerminalErrorDeduplicatesRepeatedCleanupFailures(t *testing.T) {
	terminalFailure := errors.New("repeated cleanup terminal comparison failure")
	cleanupFailure := errors.New("repeated equality cursor cleanup failure")
	cursor := &repeatedFailureEqualityCloseIterator{
		failuresRemaining: 2,
		failure: cleanupFailure,
	}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: cursor}},
		done: true,
		terminalErr: terminalFailure,
	}

	var firstMessage string
	for attempt := 1; attempt <= 3; attempt++ {
		_, err := state.Next(NewEvaluationContext())
		if !errors.Is(err, terminalFailure) || !errors.Is(err, cleanupFailure) {
			t.Fatalf("terminal Next attempt %d=%v, want both original causes", attempt, err)
		}
		if got := strings.Count(err.Error(), cleanupFailure.Error()); got != 1 {
			t.Fatalf("terminal Next attempt %d contains cleanup diagnostic %d times: %v", attempt, got, err)
		}
		if attempt == 1 {
			firstMessage = err.Error()
		} else if err.Error() != firstMessage {
			t.Fatalf("terminal diagnostic changed on attempt %d: first=%q current=%q", attempt, firstMessage, err)
		}
		if cursor.calls != attempt {
			t.Fatalf("cleanup calls after attempt %d=%d, want %d", attempt, cursor.calls, attempt)
		}
		if attempt < 3 && !cursor.pending {
			t.Fatalf("cleanup attempt %d lost pending ownership", attempt)
		}
	}

	if cursor.pending || len(state.pending) != 0 {
		t.Fatalf("successful cleanup retained state: pending=%t frames=%d", cursor.pending, len(state.pending))
	}
	_, finalErr := state.Next(NewEvaluationContext())
	if finalErr == nil || finalErr.Error() != firstMessage || cursor.calls != 3 {
		t.Fatalf("terminal replay=%v calls=%d, want stable diagnostic and no cleanup replay", finalErr, cursor.calls)
	}
}


// P10-2284: EOF finalization must retain a Close diagnostic even when the
// state immediately retries pending cleanup and successfully releases ownership.
func TestValueEqualityTableEOFReportsCloseDiagnosticAfterCleanupRecovery(t *testing.T) {
	closeFailure := errors.New("table equality EOF cursor close diagnostic")
	leftIterator := &repeatedFailureEqualityCloseIterator{
		failuresRemaining: 1,
		failure: closeFailure,
	}
	rightIterator := &repeatedFailureEqualityCloseIterator{}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(leftTable), TableValue(rightTable))
	equal, err := state.Next(NewEvaluationContext())
	if equal || !errors.Is(err, closeFailure) {
		t.Fatalf("EOF equality = (%t, %v), want false and preserved Close diagnostic", equal, err)
	}
	if leftIterator.calls != 2 {
		t.Fatalf("left Close calls = %d, want initial failure plus successful cleanup retry", leftIterator.calls)
	}
	if rightIterator.calls != 1 {
		t.Fatalf("right Close calls = %d, want one successful Close", rightIterator.calls)
	}
	if len(state.pending) != 0 || state.pendingReservation != nil {
		t.Fatalf("EOF cleanup retained state: frames=%d reservation=%p, want fully released",
			len(state.pending), state.pendingReservation)
	}
	if _, retryErr := state.Next(NewEvaluationContext()); !errors.Is(retryErr, closeFailure) {
		t.Fatalf("terminal retry error = %v, want stable historical Close diagnostic", retryErr)
	}
	if leftIterator.calls != 2 || rightIterator.calls != 1 {
		t.Fatalf("terminal retry replayed completed Close: calls=(%d,%d)", leftIterator.calls, rightIterator.calls)
	}
}


// When the left Table cursor reports a retryable Close diagnostic while
// surfacing EOF, terminalization must preserve both cursor diagnostics. The
// left cursor gets one cleanup retry; the unread right cursor is closed once
// during unwind. Both owners must be released with the shared frame reservation.
func TestValueEqualityTableEOFPreservesBothCursorCloseDiagnostics(t *testing.T) {
	leftFailure := errors.New("left table EOF Close diagnostic")
	rightFailure := errors.New("right table EOF Close diagnostic")
	leftIterator := &repeatedFailureEqualityCloseIterator{
		failuresRemaining: 1,
		failure: leftFailure,
	}
	rightIterator := &repeatedFailureEqualityCloseIterator{
		failuresRemaining: 1,
		failure: rightFailure,
	}
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(leftTable), TableValue(rightTable))
	equal, err := state.Next(NewEvaluationContext())
	if equal || !errors.Is(err, leftFailure) || !errors.Is(err, rightFailure) {
		t.Fatalf("EOF equality = (%t, %v), want both independent Close diagnostics", equal, err)
	}
	if leftIterator.calls != 2 || rightIterator.calls != 1 {
		t.Fatalf("Close attempt counts = (%d,%d), want left EOF close plus retry and one right unwind close", leftIterator.calls, rightIterator.calls)
	}
	if leftIterator.pending || rightIterator.pending {
		t.Fatalf("cursor cleanup still pending: left=%t right=%t", leftIterator.pending, rightIterator.pending)
	}
	if len(state.pending) != 0 || state.pendingReservation != nil {
		t.Fatalf("EOF cleanup retained state: frames=%d reservation=%p",
			len(state.pending), state.pendingReservation)
	}
	_, retryErr := state.Next(NewEvaluationContext())
	if !errors.Is(retryErr, leftFailure) || !errors.Is(retryErr, rightFailure) {
		t.Fatalf("terminal retry = %v, want both historical diagnostics", retryErr)
	}
	if leftIterator.calls != 2 || rightIterator.calls != 1 {
		t.Fatalf("terminal retry replayed Close: calls=(%d,%d)", leftIterator.calls, rightIterator.calls)
	}
}


// Terminal Next must unwind every nested frame, preserve independent cursor
// diagnostics, and keep the shared reservation until all retries succeed.
func TestValueEqualityTerminalNestedCleanupPreservesDiagnosticsAndReservation(t *testing.T) {
	terminalFailure := errors.New("nested terminal equality failure")
	leftFailure := errors.New("nested left cursor cleanup failure")
	rightFailure := errors.New("nested right cursor cleanup failure")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	const retainedFrames = int64(2)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes * retainedFrames); err != nil {
		t.Fatalf("reserve nested equality frames: %v", err)
	}
	left := &repeatedFailureEqualityCloseIterator{failuresRemaining: 1, failure: leftFailure}
	right := &repeatedFailureEqualityCloseIterator{failuresRemaining: 1, failure: rightFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{
			{leftTableIterator: left},
			{rightTableIterator: right},
		},
		pendingReservation: reservation,
		done: true,
		terminalErr: terminalFailure,
	}

	_, firstErr := state.Next(NewEvaluationContext())
	if !errors.Is(firstErr, terminalFailure) || !errors.Is(firstErr, leftFailure) || !errors.Is(firstErr, rightFailure) {
		t.Fatalf("first terminal Next=%v, want terminal and both nested cleanup errors", firstErr)
	}
	if left.calls != 1 || right.calls != 1 || !left.pending || !right.pending {
		t.Fatalf("first cleanup calls/states=(%d,%t),(%d,%t), want both pending after one attempt",
			left.calls, left.pending, right.calls, right.pending)
	}
	if state.pendingReservation != reservation || reservation.Bytes() != valueEqualityPairRetainedBytes*retainedFrames ||
		ctx.BytesConsumed() != valueEqualityPairRetainedBytes*retainedFrames {
		t.Fatal("first terminal cleanup released retained ownership while nested cursors remained pending")
	}

	_, secondErr := state.Next(NewEvaluationContext())
	if !errors.Is(secondErr, terminalFailure) || !errors.Is(secondErr, leftFailure) || !errors.Is(secondErr, rightFailure) {
		t.Fatalf("second terminal Next=%v, want all historical errors", secondErr)
	}
	if left.calls != 2 || right.calls != 2 || left.pending || right.pending {
		t.Fatalf("second cleanup calls/states=(%d,%t),(%d,%t), want both recovered",
			left.calls, left.pending, right.calls, right.pending)
	}
	if state.pendingReservation != nil || len(state.pending) != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered terminal state: reservation=%p frames=%d bytes=%d",
			state.pendingReservation, len(state.pending), ctx.BytesConsumed())
	}

	_, thirdErr := state.Next(NewEvaluationContext())
	if !errors.Is(thirdErr, terminalFailure) || !errors.Is(thirdErr, leftFailure) || !errors.Is(thirdErr, rightFailure) {
		t.Fatalf("third terminal Next=%v, want stable historical errors", thirdErr)
	}
	if left.calls != 2 || right.calls != 2 {
		t.Fatalf("terminal replay repeated nested cleanup: calls=(%d,%d)", left.calls, right.calls)
	}
}


// P10-2288: nested cursor cleanup and retained-byte refund failures must be
// independently retryable without losing either class of diagnostic.
func TestValueEqualityTerminalNestedCleanupAndReservationReleaseRetry(t *testing.T) {
	terminalFailure := errors.New("nested cleanup plus reservation terminal failure")
	leftFailure := errors.New("nested reservation left cursor cleanup failure")
	rightFailure := errors.New("nested reservation right cursor cleanup failure")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	const retainedFrames = int64(2)
	const retainedBytes = valueEqualityPairRetainedBytes * retainedFrames
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("reserve nested equality frames: %v", err)
	}

	left := &repeatedFailureEqualityCloseIterator{failuresRemaining: 1, failure: leftFailure}
	right := &repeatedFailureEqualityCloseIterator{failuresRemaining: 1, failure: rightFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{
			{leftTableIterator: left},
			{rightTableIterator: right},
		},
		pendingReservation: reservation,
		done: true,
		terminalErr: terminalFailure,
	}

	// Make the aggregate accounting inconsistent. Cursor cleanup can still
	// progress, but the reservation token must remain attached on refund error.
	if !ctx.releaseBytes(retainedBytes) {
		t.Fatal("failed to prepare aggregate reservation mismatch")
	}

	_, firstErr := state.Next(NewEvaluationContext())
	if !errors.Is(firstErr, terminalFailure) ||
		!errors.Is(firstErr, leftFailure) || !errors.Is(firstErr, rightFailure) {
		t.Fatalf("first terminal Next=%v, want terminal and both cursor diagnostics", firstErr)
	}
	if left.calls != 1 || right.calls != 1 || !left.pending || !right.pending {
		t.Fatalf("first cleanup state=(%d,%t),(%d,%t), want both pending after one attempt",
			left.calls, left.pending, right.calls, right.pending)
	}
	if state.pendingReservation != reservation || reservation.Bytes() != retainedBytes {
		t.Fatal("first cleanup attempt lost reservation ownership while cursors remained pending")
	}

	_, secondErr := state.Next(NewEvaluationContext())
	if !errors.Is(secondErr, terminalFailure) ||
		!errors.Is(secondErr, leftFailure) || !errors.Is(secondErr, rightFailure) {
		t.Fatalf("second terminal Next=%v, want all historical cursor diagnostics", secondErr)
	}
	if !strings.Contains(secondErr.Error(), "smaller than retained reservation release") {
		t.Fatalf("second terminal Next=%v, want reservation refund diagnostic", secondErr)
	}
	if left.calls != 2 || right.calls != 2 || left.pending || right.pending {
		t.Fatalf("second cleanup state=(%d,%t),(%d,%t), want both recovered",
			left.calls, left.pending, right.calls, right.pending)
	}
	if len(state.pending) != 0 || state.pendingReservation != reservation ||
		reservation.Bytes() != retainedBytes {
		t.Fatalf("failed refund ownership: frames=%d reservation=%p bytes=%d",
			len(state.pending), state.pendingReservation, reservation.Bytes())
	}

	// Repair the aggregate balance and retry only the outstanding refund.
	if err := ctx.consumeBytes(retainedBytes); err != nil {
		t.Fatalf("restore aggregate reservation balance: %v", err)
	}
	_, thirdErr := state.Next(NewEvaluationContext())
	if !errors.Is(thirdErr, terminalFailure) ||
		!errors.Is(thirdErr, leftFailure) || !errors.Is(thirdErr, rightFailure) ||
		!strings.Contains(thirdErr.Error(), "smaller than retained reservation release") {
		t.Fatalf("third terminal Next=%v, want stable historical diagnostics", thirdErr)
	}
	if state.pendingReservation != nil || reservation.Bytes() != 0 ||
		reservation.Context() != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered reservation: owner=%p bytes=%d context=%p consumed=%d",
			state.pendingReservation, reservation.Bytes(), reservation.Context(), ctx.BytesConsumed())
	}
	if left.calls != 2 || right.calls != 2 {
		t.Fatalf("reservation retry replayed completed cursor cleanup: calls=(%d,%d)",
			left.calls, right.calls)
	}

	_, fourthErr := state.Next(NewEvaluationContext())
	if fourthErr == nil || fourthErr.Error() != thirdErr.Error() {
		t.Fatalf("terminal diagnostic changed after full recovery: third=%v fourth=%v",
			thirdErr, fourthErr)
	}
	if left.calls != 2 || right.calls != 2 {
		t.Fatalf("terminal retry replayed cursor cleanup: calls=(%d,%d)", left.calls, right.calls)
	}
}


// A completed diagnostic in an earlier frame must survive while a later
// frame's child cleanup is retried. The earlier callback must not be replayed,
// and the shared reservation must remain owned until every frame is detached.
func TestValueEqualityClosePreservesDiagnosticAcrossFrameRetry(t *testing.T) {
	completedErr := errors.New("earlier equality frame completed with diagnostic")
	pendingErr := errors.New("later equality frame cleanup pending")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	const retainedFrames = int64(2)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes * retainedFrames); err != nil {
		t.Fatalf("reserve equality frames: %v", err)
	}

	completed := &completedDiagnosticEqualityCloseIterator{closeErr: completedErr}
	pending := &retryableEqualityCloseIterator{closeErr: pendingErr}
	state := &valueEqualityState{
		pending: []valueEqualityPair{
			{leftTableIterator: completed},
			{rightTableIterator: pending},
		},
		pendingReservation: reservation,
	}

	firstErr := state.Close()
	if !errors.Is(firstErr, completedErr) || !errors.Is(firstErr, pendingErr) {
		t.Fatalf("first Close = %v, want both completed and retryable diagnostics", firstErr)
	}
	if !errors.Is(state.cleanupErr, completedErr) || errors.Is(state.cleanupErr, pendingErr) {
		t.Fatalf("cached cleanup diagnostic = %v, want only completed-frame diagnostic", state.cleanupErr)
	}
	if completed.calls != 1 || pending.calls != 1 || !pending.pending {
		t.Fatalf("first cleanup calls/states: completed=%d pending=(%d,%t), want 1/(1,true)",
			completed.calls, pending.calls, pending.pending)
	}
	if len(state.pending) != 2 {
		t.Fatalf("first cleanup retained %d frames, want both original frames while one child remains pending", len(state.pending))
	}
	if state.pending[0].leftTableIterator != nil || state.pending[0].rightTableIterator != nil ||
		state.pending[1].leftTableIterator != nil || state.pending[1].rightTableIterator != pending ||
		state.pendingReservation != reservation || reservation.Context() != ctx ||
		reservation.Bytes() != valueEqualityPairRetainedBytes*retainedFrames {
		t.Fatalf("first cleanup ownership: earlier child=%p later child=%p reservation=%p/%d; want only later child pending and full token retained",
			state.pending[0].leftTableIterator, state.pending[1].rightTableIterator,
			state.pendingReservation, reservation.Bytes())
	}
	if got := ctx.BytesConsumed(); got != valueEqualityPairRetainedBytes*retainedFrames {
		t.Fatalf("bytes after first Close = %d, want retained %d", got, valueEqualityPairRetainedBytes*retainedFrames)
	}

	// Simulate an independent aggregate refund failure after the pending
	// child has recovered. The completed diagnostic and reservation ownership
	// must survive this second cleanup phase without replaying either child.
	if !ctx.releaseBytes(valueEqualityPairRetainedBytes * retainedFrames) {
		t.Fatal("failed to prepare aggregate reservation mismatch")
	}
	retryErr := state.Close()
	if retryErr == nil || !strings.Contains(retryErr.Error(), "smaller than retained reservation release") {
		t.Fatalf("retry Close = %v, want reservation refund diagnostic", retryErr)
	}
	if !errors.Is(state.cleanupErr, completedErr) || errors.Is(state.cleanupErr, pendingErr) {
		t.Fatalf("historical cleanup diagnostic = %v, want only the completed child diagnostic", state.cleanupErr)
	}
	if completed.calls != 1 || pending.calls != 2 || pending.pending {
		t.Fatalf("retry cleanup replayed completed work or missed pending child: completed=%d pending=(%d,%t)",
			completed.calls, pending.calls, pending.pending)
	}
	if len(state.pending) != 0 || state.pendingReservation != reservation ||
		reservation.Bytes() != valueEqualityPairRetainedBytes*retainedFrames {
		t.Fatalf("refund failure lost reservation: frames=%d token=%p bytes=%d",
			len(state.pending), state.pendingReservation, reservation.Bytes())
	}

	if err := ctx.consumeBytes(valueEqualityPairRetainedBytes * retainedFrames); err != nil {
		t.Fatalf("restore aggregate reservation balance: %v", err)
	}
	thirdErr := state.Close()
	if thirdErr != nil || state.pendingReservation != nil || reservation.Bytes() != 0 ||
		ctx.BytesConsumed() != 0 || completed.calls != 1 || pending.calls != 2 {
		t.Fatalf("reservation recovery = %v owner=%p bytes=%d context=%d calls=(%d,%d)",
			thirdErr, state.pendingReservation, reservation.Bytes(), ctx.BytesConsumed(), completed.calls, pending.calls)
	}

	// The completed diagnostic is not replayed by Close, but it must remain
	// available to the terminal comparison result after child and refund retries.
	state.finish(true)
	if !errors.Is(state.terminalErr, completedErr) || state.cleanupErr != nil || state.equal {
		t.Fatalf("terminal state: err=%v cleanupErr=%v equal=%t, want historical diagnostic retained and equality rejected",
			state.terminalErr, state.cleanupErr, state.equal)
	}
}

type matrixEqualityCleanupIterator struct {
	calls int
	pending bool
	firstErr error
}

func (it *matrixEqualityCleanupIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *matrixEqualityCleanupIterator) Close() error {
	it.calls++
	if it.calls == 1 {
		if it.pending {
			return it.firstErr
		}
		return it.firstErr
	}
	if it.pending {
		it.pending = false
		return nil
	}
	return nil
}

func (it *matrixEqualityCleanupIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2051 exercises mixed completed-diagnostic and retryable cleanup across
// several nested equality frames. Every bit mask is a deterministic ownership
// layout, avoiding a flaky random test while covering all 62 mixed layouts.
func TestValueEqualityCloseMixedCleanupAcrossNestedFrames(t *testing.T) {
	const frames = 3
	const resources = frames * 2
	for mask := 1; mask < (1<<resources)-1; mask++ {
		t.Run(fmt.Sprintf("mask-%02x", mask), func(t *testing.T) {
			ctx := NewEvaluationContext()
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(valueEqualityPairRetainedBytes * frames); err != nil {
				t.Fatalf("reserve frames: %v", err)
			}

			state := &valueEqualityState{
				pending: make([]valueEqualityPair, frames),
				pendingReservation: reservation,
			}
			iterators := make([]*matrixEqualityCleanupIterator, resources)
			firstErrors := make([]error, resources)
			for i := 0; i < resources; i++ {
				retry := mask&(1<<i) != 0
				firstErrors[i] = fmt.Errorf("cleanup diagnostic resource %d", i)
				iterators[i] = &matrixEqualityCleanupIterator{
					pending: retry,
					firstErr: firstErrors[i],
				}
				owner := &state.pending[i/2]
				if i%2 == 0 {
					owner.leftTableIterator = iterators[i]
				} else {
					owner.rightTableIterator = iterators[i]
				}
			}

			firstErr := state.Close()
			for i, want := range firstErrors {
				if !errors.Is(firstErr, want) {
					t.Fatalf("first Close error does not contain resource %d diagnostic: %v", i, firstErr)
				}
			}
			for i, diagnostic := range firstErrors {
				wantRetained := mask&(1<<i) == 0
				if errors.Is(state.cleanupErr, diagnostic) != wantRetained {
					t.Fatalf("resource %d cached diagnostic=%t, want completed=%t; cleanupErr=%v",
						i, errors.Is(state.cleanupErr, diagnostic), wantRetained, state.cleanupErr)
				}
			}
			if len(state.pending) != frames || state.pendingReservation != reservation {
				t.Fatalf("first Close discarded pending ownership: frames=%d reservation=%p", len(state.pending), state.pendingReservation)
			}
			if got := ctx.BytesConsumed(); got != valueEqualityPairRetainedBytes*frames {
				t.Fatalf("bytes after partial cleanup = %d, want %d", got, valueEqualityPairRetainedBytes*frames)
			}
			for i, iterator := range iterators {
				if iterator.calls != 1 {
					t.Fatalf("resource %d first Close calls=%d, want 1", i, iterator.calls)
				}
				attached := false
				pair := &state.pending[i/2]
				if i%2 == 0 {
					attached = pair.leftTableIterator != nil
				} else {
					attached = pair.rightTableIterator != nil
				}
				if attached != (mask&(1<<i) != 0) {
					t.Fatalf("resource %d attached=%t, want retryable=%t", i, attached, mask&(1<<i) != 0)
				}
			}

			if err := state.Close(); err != nil {
				t.Fatalf("second Close should recover pending resources: %v", err)
			}
			if len(state.pending) != 0 || state.pendingReservation != nil || ctx.BytesConsumed() != 0 {
				t.Fatalf("recovered state: frames=%d reservation=%p bytes=%d", len(state.pending), state.pendingReservation, ctx.BytesConsumed())
			}
			// A successful retry releases ownership but must not erase
			// diagnostics from resources whose cleanup completed with an error.
			state.finish(true)
			for i, diagnostic := range firstErrors {
				wantRetained := mask&(1<<i) == 0
				if errors.Is(state.terminalErr, diagnostic) != wantRetained {
					t.Fatalf("resource %d terminal diagnostic=%t, want completed=%t; terminalErr=%v",
						i, errors.Is(state.terminalErr, diagnostic), wantRetained, state.terminalErr)
				}
			}
			if state.equal {
				t.Fatal("comparison reported equal despite completed cleanup diagnostics")
			}
			for i, iterator := range iterators {
				wantCalls := 1
				if mask&(1<<i) != 0 {
					wantCalls = 2
				}
				if iterator.calls != wantCalls || iterator.pending {
					t.Fatalf("resource %d final calls=%d pending=%t, want calls=%d pending=false", i, iterator.calls, iterator.pending, wantCalls)
				}
			}
			if err := state.Close(); err != nil {
				t.Fatalf("third Close should be idempotent: %v", err)
			}
			for i, iterator := range iterators {
				wantCalls := 1
				if mask&(1<<i) != 0 {
					wantCalls = 2
				}
				if iterator.calls != wantCalls {
					t.Fatalf("third Close replayed resource %d: calls=%d want=%d", i, iterator.calls, wantCalls)
				}
			}
		})
	}
}
