package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

type equalityIdentityCallable struct{ marker int }

func (c *equalityIdentityCallable) Call(arguments []Value) Value {
	return NullValue()
}

// Structural equality preserves generated callback results. Each input Value
// owns an independent generator cache, so both retained slots are charged to
// the context that first publishes them, independently of the equality frame.
func TestValueEqualityDynamicListTraversalChargesPersistentGeneratorCache(t *testing.T) {
	leftCalls, rightCalls := 0, 0
	makeList := func(calls *int) Value {
		generator := &listGeneratorData{}
		generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			*calls++
			if index > 0 {
				return Value{}, false, nil
			}
			return NumberFromInt64(7), true, nil
		}
		return Value{kind: KindList, listGenerator: generator}
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	state := newValueEqualityState(makeList(&leftCalls), makeList(&rightCalls))
	if equal, err := state.Next(ctx); err != nil || !equal {
		t.Fatalf("equality Next = (%t, %v), want equal", equal, err)
	}
	wantCacheBytes := 2 * equalityGeneratorCacheSlotBytes
	if got := ctx.BytesConsumed(); got != wantCacheBytes {
		t.Fatalf("equality traversal retained %d generator-cache bytes, want two persistent cache charges %d", got, wantCacheBytes)
	}
	if leftCalls != 2 || rightCalls != 2 {
		t.Fatalf("generator calls left=%d right=%d, want one item and one EOF read each", leftCalls, rightCalls)
	}
}

func TestValueEqualityComparesTypeValuesStructurally(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left := TypeValue(semantic.Type{
		Kind: semantic.TypeRecord,
		Fields: []semantic.TypeField{
			{Name: "id", Type: number},
			{Name: "name", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
		},
	})
	right := TypeValue(semantic.Type{
		Kind: semantic.TypeRecord,
		Fields: []semantic.TypeField{
			{Name: "name", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
			{Name: "id", Type: number},
		},
	})
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if !equal {
		t.Fatal("structurally equal type values must compare equal")
	}
}

func TestValueEqualityComparesFunctionValuesByIdentity(t *testing.T) {
	callable := &equalityIdentityCallable{marker: 1}
	same := FunctionValue(callable)
	other := FunctionValue(&equalityIdentityCallable{marker: 1})

	equal, err := valuesEqualWithContext(same, same, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if !equal {
		t.Fatal("the same callable object must compare equal to itself")
	}

	equal, err = valuesEqualWithContext(same, other, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("distinct callable objects must not compare equal")
	}
}

func TestValueEqualityComparesStructuredErrors(t *testing.T) {
	reasonA, err := RecordValue(
		RecordField{Name: "code", Value: NumberFromInt64(7)},
		RecordField{Name: "detail", Value: TextValue("invalid input")},
	)
	if err != nil {
		t.Fatal(err)
	}
	reasonB, err := RecordValue(
		RecordField{Name: "detail", Value: TextValue("invalid input")},
		RecordField{Name: "code", Value: NumberFromInt64(7)},
	)
	if err != nil {
		t.Fatal(err)
	}
	left := ErrorValue("request failed", reasonA)
	right := ErrorValue("request failed", reasonB)
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if !equal {
		t.Fatal("errors with equal messages and structurally equal reasons must compare equal")
	}

	differentMessage := ErrorValue("different message", reasonB)
	equal, err = valuesEqualWithContext(left, differentMessage, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("error messages must participate in equality")
	}

	differentReason := ErrorValue("request failed", TextValue("different reason"))
	equal, err = valuesEqualWithContext(left, differentReason, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("error reasons must participate in equality")
	}
}

func TestValueEqualityDoesNotTreatTypedNilCallablesAsIdentical(t *testing.T) {
	var callable *equalityIdentityCallable
	value := FunctionValue(callable)
	equal, err := valuesEqualWithContext(value, value, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("typed-nil callable values must not compare equal by their zero pointer")
	}
}

type retryableEqualityCloseIterator struct {
	calls                  int
	pending                bool
	closeErr               error
	closeFailuresRemaining int
}

func (it *retryableEqualityCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *retryableEqualityCloseIterator) Close() error {
	it.calls++
	if it.closeFailuresRemaining > 0 {
		it.closeFailuresRemaining--
		it.pending = true
		return it.closeErr
	}
	if it.calls == 1 {
		it.pending = true
		return it.closeErr
	}
	it.pending = false
	return nil
}

func (it *retryableEqualityCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestValueEqualityCloseRetriesAllPendingChildrenWithoutReplayingSuccess(t *testing.T) {
	leftFailure := errors.New("left equality cursor cleanup failed")
	rightFailure := errors.New("right equality cursor cleanup failed")
	left := &retryableEqualityCloseIterator{closeErr: leftFailure}
	right := &retryableEqualityCloseIterator{closeErr: rightFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{
			leftTableIterator: left,
			rightTableIterator: right,
		}},
	}

	firstErr := state.Close()
	if !errors.Is(firstErr, leftFailure) || !errors.Is(firstErr, rightFailure) {
		t.Fatalf("first Close error = %v, want both child cleanup failures", firstErr)
	}
	if left.calls != 1 || right.calls != 1 || !left.pending || !right.pending {
		t.Fatalf("first child states: left=(%d,%v), right=(%d,%v), want both attempted and pending",
			left.calls, left.pending, right.calls, right.pending)
	}
	if !state.hasPendingCleanup() {
		t.Fatal("equality state did not retain pending child cleanup ownership")
	}

	if err := state.Close(); err != nil {
		t.Fatalf("second Close = %v, want successful cleanup retry", err)
	}
	if left.calls != 2 || right.calls != 2 || left.pending || right.pending {
		t.Fatalf("second child states: left=(%d,%v), right=(%d,%v), want both cleared",
			left.calls, left.pending, right.calls, right.pending)
	}
	if state.hasPendingCleanup() || len(state.pending) != 0 {
		t.Fatal("equality state retained child frames after cleanup completed")
	}

	if err := state.Close(); err != nil {
		t.Fatalf("idempotent third Close = %v", err)
	}
	if left.calls != 2 || right.calls != 2 {
		t.Fatalf("third Close replayed completed child cleanup: left=%d right=%d", left.calls, right.calls)
	}
}

func TestValueEqualityPopPendingPreservesFrameWhenReservationRefundFails(t *testing.T) {
	context := NewEvaluationContext()
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes - 1); err != nil {
		t.Fatalf("reserve test bytes: %v", err)
	}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{}, {}},
		pendingReservation: reservation,
	}
	before := reservation.Bytes()

	if err := state.popPending(); err == nil {
		t.Fatal("popPending succeeded with an undersized retained reservation")
	}
	if len(state.pending) != 2 {
		t.Fatalf("pending frames = %d, want 2 after failed refund", len(state.pending))
	}
	if got := reservation.Bytes(); got != before {
		t.Fatalf("reservation bytes = %d, want unchanged %d", got, before)
	}

	if err := state.Close(); err != nil {
		t.Fatalf("Close after failed frame refund = %v", err)
	}
	if len(state.pending) != 0 || state.pendingReservation != nil {
		t.Fatal("Close did not release retained frame and reservation after failed refund")
	}
}

func TestValueEqualityNestedErrorReasonsRespectDepthLimit(t *testing.T) {
	left := NullValue()
	right := NullValue()
	for i := 0; i <= maxValueEqualityDepth; i++ {
		left = ErrorValue("nested", left)
		right = ErrorValue("nested", right)
	}
	_, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if !errors.Is(err, ErrValueEqualityDepthLimit) {
		t.Fatalf("nested error equality error = %v, want ErrValueEqualityDepthLimit", err)
	}
}

type completedDiagnosticEqualityCloseIterator struct {
	calls    int
	closeErr error
}

func (it *completedDiagnosticEqualityCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *completedDiagnosticEqualityCloseIterator) Close() error {
	it.calls++
	return it.closeErr
}

func (*completedDiagnosticEqualityCloseIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestValueEqualityPairPreservesCompletedDiagnosticWhileSiblingRetries(t *testing.T) {
	completedFailure := errors.New("left equality cursor completed with diagnostic")
	pendingFailure := errors.New("right equality cursor cleanup pending")
	left := &completedDiagnosticEqualityCloseIterator{closeErr: completedFailure}
	right := &retryableEqualityCloseIterator{closeErr: pendingFailure}
	pair := &valueEqualityPair{leftTableIterator: left, rightTableIterator: right}

	var completedErr error
	firstErr := closeValueEqualityPairTableIterators(pair, &completedErr)
	if !errors.Is(firstErr, completedFailure) || !errors.Is(firstErr, pendingFailure) {
		t.Fatalf("first close error = %v, want both child diagnostics", firstErr)
	}
	if !errors.Is(completedErr, completedFailure) || errors.Is(completedErr, pendingFailure) {
		t.Fatalf("completed diagnostic accumulator = %v, want only completed left diagnostic", completedErr)
	}
	if pair.leftTableIterator != nil || pair.rightTableIterator == nil {
		t.Fatal("cleanup ownership = (left detached, right retained) expected")
	}
	if left.calls != 1 || right.calls != 1 {
		t.Fatalf("first close calls = (%d,%d), want (1,1)", left.calls, right.calls)
	}

	if err := closeValueEqualityPairTableIterators(pair, &completedErr); err != nil {
		t.Fatalf("right cursor cleanup retry = %v", err)
	}
	if !errors.Is(completedErr, completedFailure) {
		t.Fatalf("completed diagnostic lost after sibling retry: %v", completedErr)
	}
	if left.calls != 1 || right.calls != 2 {
		t.Fatalf("retry close calls = (%d,%d), want (1,2)", left.calls, right.calls)
	}
	if pair.leftTableIterator != nil || pair.rightTableIterator != nil {
		t.Fatal("completed cleanup left retained a cursor")
	}
}

func TestValueEqualityStateClosePreservesCompletedDiagnosticAcrossSiblingRetry(t *testing.T) {
	completedFailure := errors.New("left equality cursor completed with diagnostic")
	pendingFailure := errors.New("right equality cursor cleanup pending")
	left := &completedDiagnosticEqualityCloseIterator{closeErr: completedFailure}
	right := &retryableEqualityCloseIterator{closeErr: pendingFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: left, rightTableIterator: right}},
	}

	firstErr := state.Close()
	if !errors.Is(firstErr, completedFailure) || !errors.Is(firstErr, pendingFailure) {
		t.Fatalf("first state Close error = %v, want both child diagnostics", firstErr)
	}
	if !errors.Is(state.cleanupErr, completedFailure) || errors.Is(state.cleanupErr, pendingFailure) {
		t.Fatalf("state cleanup diagnostic = %v, want only completed left diagnostic", state.cleanupErr)
	}
	if len(state.pending) != 1 || state.pending[0].leftTableIterator != nil || state.pending[0].rightTableIterator == nil {
		t.Fatal("first state Close did not retain only the retryable right cursor")
	}

	retryErr := state.Close()
	if retryErr != nil {
		t.Fatalf("retry state Close error = %v, want only diagnostics from the successful retry", retryErr)
	}
	if left.calls != 1 || right.calls != 2 {
		t.Fatalf("state Close calls = (%d,%d), want (1,2)", left.calls, right.calls)
	}
	if len(state.pending) != 0 || state.cleanupErr == nil || !errors.Is(state.cleanupErr, completedFailure) {
		t.Fatalf("state after retry: pending=%d cleanupErr=%v; want no pending cursors and retained diagnostic", len(state.pending), state.cleanupErr)
	}
}

func TestValueEqualityPairCompletionRetainsRetryableTableCursors(t *testing.T) {
	leftFailure := errors.New("left completion cleanup failed")
	rightFailure := errors.New("right completion cleanup failed")
	left := &retryableEqualityCloseIterator{closeErr: leftFailure}
	right := &retryableEqualityCloseIterator{closeErr: rightFailure}
	pair := &valueEqualityPair{
		leftTableIterator: left,
		rightTableIterator: right,
	}

	var completedErr error
	firstErr := closeValueEqualityPairTableIterators(pair, &completedErr)
	if !errors.Is(firstErr, leftFailure) || !errors.Is(firstErr, rightFailure) {
		t.Fatalf("first completion close error = %v, want both child failures", firstErr)
	}
	if pair.leftTableIterator == nil || pair.rightTableIterator == nil {
		t.Fatal("completion close detached a cursor with pending cleanup")
	}
	if left.calls != 1 || right.calls != 1 {
		t.Fatalf("first close calls = (%d,%d), want (1,1)", left.calls, right.calls)
	}

	if err := closeValueEqualityPairTableIterators(pair, &completedErr); err != nil {
		t.Fatalf("completion cleanup retry = %v", err)
	}
	if pair.leftTableIterator != nil || pair.rightTableIterator != nil {
		t.Fatal("successful retry did not detach both completed cursors")
	}
	if left.calls != 2 || right.calls != 2 {
		t.Fatalf("retry close calls = (%d,%d), want (2,2)", left.calls, right.calls)
	}
	if err := closeValueEqualityPairTableIterators(pair, &completedErr); err != nil {
		t.Fatalf("idempotent completion close = %v", err)
	}
	if left.calls != 2 || right.calls != 2 {
		t.Fatal("completion close replayed an already completed cursor")
	}
}

func TestValueEqualityTerminalCleanupRetryErrorsRemainObservable(t *testing.T) {
	terminalErr := errors.New("equality comparison already failed")
	closeErr := errors.New("terminal iterator cleanup failed")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	iterator := &retryableEqualityCloseIterator{closeErr: closeErr}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: iterator}},
		pendingReservation: reservation,
		terminalErr: terminalErr,
	}

	if equal, err := state.Next(ctx); equal || !errors.Is(err, terminalErr) || !errors.Is(err, closeErr) {
		t.Fatalf("first terminal Next = (%t, %v), want terminal and cleanup errors", equal, err)
	}
	if iterator.calls != 1 || !iterator.pending {
		t.Fatalf("first cleanup state = (%d,%t), want pending first close", iterator.calls, iterator.pending)
	}
	if got := ctx.BytesConsumed(); got != valueEqualityPairRetainedBytes {
		t.Fatalf("bytes after pending cleanup = %d, want reservation retained (%d)", got, valueEqualityPairRetainedBytes)
	}

	if equal, err := state.Next(ctx); equal || !errors.Is(err, terminalErr) || !errors.Is(err, closeErr) {
		t.Fatalf("second terminal Next = (%t, %v), want sticky terminal and cleanup errors", equal, err)
	}
	if iterator.calls != 2 || iterator.pending {
		t.Fatalf("second cleanup state = (%d,%t), want cleanup completed", iterator.calls, iterator.pending)
	}
	if state.pendingReservation != nil {
		t.Fatal("reservation token remained after terminal cleanup completed")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after terminal cleanup = %d, want zero", got)
	}
}

type panickingEqualityCleanupStateIterator struct {
	closeCalls int
	closeErr   error
}

func (it *panickingEqualityCleanupStateIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *panickingEqualityCleanupStateIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (*panickingEqualityCleanupStateIterator) tableIteratorCleanupPending() bool {
	panic("cleanup-state probe failed")
}

// A third-party iterator may implement the optional cleanup-state contract
// incorrectly. Equality cleanup must contain that panic and retain ownership
// conservatively rather than crashing or silently detaching the cursor.
func TestValueEqualityCloseContainsCleanupStateProbePanic(t *testing.T) {
	closeErr := errors.New("cursor close failed")
	iterator := &panickingEqualityCleanupStateIterator{closeErr: closeErr}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: iterator}},
	}

	err := state.Close()
	if !errors.Is(err, closeErr) {
		t.Fatalf("Close error = %v, want original cursor close failure", err)
	}
	if err == nil || !strings.Contains(err.Error(), "cleanup-state query panicked") {
		t.Fatalf("Close error = %v, want contained cleanup-state panic diagnostic", err)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("cursor Close calls = %d, want 1", iterator.closeCalls)
	}
	if len(state.pending) != 1 || state.pending[0].leftTableIterator == nil {
		t.Fatal("equality detached cursor after cleanup-state probe panic")
	}
	if !state.hasPendingCleanup() {
		t.Fatal("equality lost pending ownership after cleanup-state probe panic")
	}

	// The probe is still broken, so a retry must remain observable and retain
	// the cursor. It must not panic through the public cleanup boundary.
	retryErr := state.Close()
	if retryErr == nil || !strings.Contains(retryErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("retry Close error = %v, want contained probe panic", retryErr)
	}
	if iterator.closeCalls != 2 {
		t.Fatalf("cursor Close calls after retry = %d, want 2", iterator.closeCalls)
	}
	if len(state.pending) != 1 || state.pending[0].leftTableIterator == nil {
		t.Fatal("retry detached cursor while cleanup status remained unknowable")
	}
}

type emptyEqualityTableIterator struct{}

func (emptyEqualityTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (emptyEqualityTableIterator) Close() error { return nil }

func TestValueEqualityTableOpenCleanupFailureRetainsTerminalDiagnosticAfterRecovery(t *testing.T) {
	openFailure := errors.New("right equality table iterator open failed")
	cleanupFailure := errors.New("left equality table iterator cleanup failed")
	columns := []TableColumn{{Name: "id"}}

	var leftOpens int
	var leftIterator *retryableEqualityCloseIterator
	left, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		leftOpens++
		if leftOpens == 1 {
			leftIterator = &retryableEqualityCloseIterator{closeErr: cleanupFailure}
			return leftIterator, nil
		}
		return &emptyEqualityTableIterator{}, nil
	})
	if err != nil {
		t.Fatalf("create left lazy table: %v", err)
	}

	var rightOpens int
	right, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		rightOpens++
		if rightOpens == 1 {
			return nil, openFailure
		}
		return &emptyEqualityTableIterator{}, nil
	})
	if err != nil {
		t.Fatalf("create right lazy table: %v", err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	equal, firstErr := state.Next(NewEvaluationContext())
	if equal || !errors.Is(firstErr, openFailure) || !errors.Is(firstErr, cleanupFailure) {
		t.Fatalf("first equality Next=(%t,%v), want both open and retryable cleanup failures", equal, firstErr)
	}
	if leftOpens != 1 || rightOpens != 1 || leftIterator == nil || !leftIterator.pending {
		t.Fatalf("first attempt: opens=(%d,%d), iterator=%#v; want one open each and retained cleanup",
			leftOpens, rightOpens, leftIterator)
	}

	// A failed peer factory makes this comparison terminal once the already
	// opened cursor cannot be released. Recovery releases ownership, but must
	// not silently restart the comparison or erase the diagnostic already
	// returned to the caller.
	equal, retryErr := state.Next(NewEvaluationContext())
	if equal || !errors.Is(retryErr, openFailure) || !errors.Is(retryErr, cleanupFailure) {
		t.Fatalf("equality cleanup retry=(%t,%v), want stable open and cleanup diagnostics", equal, retryErr)
	}
	if leftIterator.calls != 2 || leftIterator.pending {
		t.Fatalf("left cleanup state=(%d,%t), want recovered on second Close", leftIterator.calls, leftIterator.pending)
	}
	if leftOpens != 1 || rightOpens != 1 {
		t.Fatalf("cleanup retry reopened factories=(%d,%d), want (1,1)", leftOpens, rightOpens)
	}
	if state.hasPendingCleanup() {
		t.Fatal("recovered terminal cleanup retained equality-owned resources")
	}

	equal, repeatedErr := state.Next(NewEvaluationContext())
	if equal || repeatedErr != retryErr {
		t.Fatalf("repeated equality Next=(%t,%v), want stable diagnostic %v", equal, repeatedErr, retryErr)
	}
	if leftIterator.calls != 2 || leftOpens != 1 || rightOpens != 1 {
		t.Fatalf("terminal replay changed work: close=%d opens=(%d,%d)", leftIterator.calls, leftOpens, rightOpens)
	}
}
