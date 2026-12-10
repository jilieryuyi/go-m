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

func TestValueEqualityComparesTypeValuesStructurally(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left := TypeValue(semantic.Type{
		Kind: semantic.TypeRecord,
		Fields: []semantic.TypeField{
			{Name: "id", Type: number},
			{Name: "name", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
		},
	})
	right := semantic.TypeValue(semantic.Type{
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
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

type equalityIdentityCallable struct{ marker int }

func (c *equalityIdentityCallable) Call(arguments []Value) Value {
	return NullValue()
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
	right := semantic.TypeValue(semantic.Type{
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
	calls int
	pending bool
	closeErr error
}

func (it *retryableEqualityCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *retryableEqualityCloseIterator) Close() error {
	it.calls++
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

func TestValueEqualityPairCompletionRetainsRetryableTableCursors(t *testing.T) {
	leftFailure := errors.New("left completion cleanup failed")
	rightFailure := errors.New("right completion cleanup failed")
	left := &retryableEqualityCloseIterator{closeErr: leftFailure}
	right := &retryableEqualityCloseIterator{closeErr: rightFailure}
	pair := &valueEqualityPair{
		leftTableIterator: left,
		rightTableIterator: right,
	}

	firstErr := closeValueEqualityPairTableIterators(pair)
	if !errors.Is(firstErr, leftFailure) || !errors.Is(firstErr, rightFailure) {
		t.Fatalf("first completion close error = %v, want both child failures", firstErr)
	}
	if pair.leftTableIterator == nil || pair.rightTableIterator == nil {
		t.Fatal("completion close detached a cursor with pending cleanup")
	}
	if left.calls != 1 || right.calls != 1 {
		t.Fatalf("first close calls = (%d,%d), want (1,1)", left.calls, right.calls)
	}

	if err := closeValueEqualityPairTableIterators(pair); err != nil {
		t.Fatalf("completion cleanup retry = %v", err)
	}
	if pair.leftTableIterator != nil || pair.rightTableIterator != nil {
		t.Fatal("successful retry did not detach both completed cursors")
	}
	if left.calls != 2 || right.calls != 2 {
		t.Fatalf("retry close calls = (%d,%d), want (2,2)", left.calls, right.calls)
	}
	if err := closeValueEqualityPairTableIterators(pair); err != nil {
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
	closeErr error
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
