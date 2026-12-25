package runtime

import (
	"errors"
	"strings"
	"testing"
)

func TestTransformColumnsIteratorPropagatesWorkingSetReleaseFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})
	secondRow := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(2)})
	context := NewEvaluationContextWithLimits(nil, 10, 4096)
	mismatchedOwner := NewEvaluationContextWithLimits(nil, 10, 0)
	callbackCalls := 0
	var iterator *transformColumnsTableIterator
	transform := FunctionValue(&NativeFunction{
		Name:       "CorruptWorkingSetAccounting",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			// Next reserves 64 bytes for its row working set before invoking
			// this callback. Redirect that exact token to an empty owner to model
			// a lost owner ledger. The pending output reservation is charged
			// separately to context and must not mask this cleanup failure.
			if callbackCalls == 1 {
				iterator.workingSet.reservation.mu.Lock()
				iterator.workingSet.reservation.context = mismatchedOwner
				// Inflate only the token's claimed balance. The zero-byte
				// mismatched owner cannot possibly refund it, even if another
				// fixture change later adds unrelated bytes to the test context.
				iterator.workingSet.reservation.bytes = 65
				iterator.workingSet.reservation.mu.Unlock()
			}
			return args[0], nil
		},
	})
	iterator = &transformColumnsTableIterator{
		inner: &sliceTableIterator{rows: []Value{row, secondRow}},
		operations: map[string]TableColumnTransform{
			"value": {Column: "value", Function: transform},
		},
	}
	value, ok, err := iterator.Next(context)
	if err == nil || !strings.Contains(err.Error(), "working set cleanup") {
		t.Fatalf("Next error = %v, want working-set cleanup failure", err)
	}
	if ok || value.Kind() != KindInvalid {
		t.Fatalf("Next = (%v, %t), want no published row after cleanup failure", value, ok)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("cleanup failure should remain retryable, terminal error = %v", iterator.terminalErr)
	}
	if iterator.workingSet == nil {
		t.Fatal("failed working-set owner was discarded; want retryable owner retained")
	}
	if !iterator.hasPendingResult || iterator.pendingResult.Kind() != KindRecord {
		t.Fatal("completed transformed row was lost after refund failure")
	}
	if callbackCalls != 1 {
		t.Fatalf("transform callback calls after failed refund=%d, want 1", callbackCalls)
	}
	// Repair the aggregate ledger and retry the same owner. The pending result
	// must be published without invoking the transformation callback again.
	iterator.workingSet.reservation.mu.Lock()
	iterator.workingSet.reservation.context = context
	iterator.workingSet.reservation.bytes = 64
	iterator.workingSet.reservation.mu.Unlock()
	// The original 64-byte charge is still present in context: the failed
	// refund only redirected the reservation token, it did not remove that
	// charge. Reattaching the token restores ownership; charging another 64
	// bytes here would manufacture a leak after the successful refund.
	value, ok, err = iterator.Next(context)
	if err != nil || !ok {
		t.Fatalf("retry Next = (%v, %t, %v), want successful pending row", value, ok, err)
	}
	firstValue, found := value.Field("value")
	if !found || firstValue.String() != "1" {
		t.Fatalf("recovered first row value=%v found=%t, want 1", firstValue, found)
	}
	// The direct inner iterator releases its temporary RecordValue staging
	// reservation before returning; only a validating wrapper charges the
	// normalized row that crosses the public table cursor boundary.
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after first direct result=%d, want 0", got)
	}
	if iterator.workingSet != nil {
		t.Fatal("working-set owner remains after successful retry")
	}
	if callbackCalls != 1 {
		t.Fatalf("transform callback calls after retry=%d, want exactly 1", callbackCalls)
	}
	value, ok, err = iterator.Next(context)
	if err != nil || !ok {
		t.Fatalf("second row Next = (%v, %t, %v), want next source row", value, ok, err)
	}
	secondValue, found := value.Field("value")
	if !found || secondValue.String() != "2" {
		t.Fatalf("second row value=%v found=%t, want 2", secondValue, found)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after second direct result=%d, want 0", got)
	}
	if callbackCalls != 2 {
		t.Fatalf("transform callback calls after next row=%d, want 2", callbackCalls)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cleanup retry = %d, want 0", got)
	}
}

type p101991TransformCloseRetryChild struct {
	calls   int
	pending bool
	failure error
}

func (it *p101991TransformCloseRetryChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p101991TransformCloseRetryChild) Close() error {
	it.calls++
	if it.calls == 1 {
		return it.failure
	}
	it.pending = false
	return nil
}

func (it *p101991TransformCloseRetryChild) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestTransformColumnsCloseRetriesWorkingSetAndChildCleanupTogether(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	childFailure := errors.New("P10-1991 TransformColumns child cleanup failure")
	child := &p101991TransformCloseRetryChild{pending: true, failure: childFailure}
	iterator := &transformColumnsTableIterator{inner: child, workingSet: workingSet}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, childFailure) || !strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want independent working-set and child failures", firstErr)
	}
	if iterator.workingSet != workingSet || iterator.inner != child || !iterator.tableIteratorCleanupPending() || child.calls != 1 {
		t.Fatalf("first Close lost cleanup ownership: workingSet=%p inner=%v pending=%t childCalls=%d", iterator.workingSet, iterator.inner, iterator.tableIteratorCleanupPending(), child.calls)
	}

	// Repair the accounting ledger so the same working-set owner can refund.
	repairWorkingSetReleaseFailure(t, ctx)
	secondErr := iterator.Close()
	if secondErr != nil {
		t.Fatalf("second Close=%v, want nil after child recovery", secondErr)
	}
	if iterator.workingSet != nil || iterator.inner != nil || iterator.tableIteratorCleanupPending() || child.calls != 2 {
		t.Fatalf("second Close did not finish both owners: workingSet=%p inner=%v pending=%t childCalls=%d", iterator.workingSet, iterator.inner, iterator.tableIteratorCleanupPending(), child.calls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v, want nil", err)
	}
	if child.calls != 2 {
		t.Fatalf("idempotent Close replayed child callback: calls=%d", child.calls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cleanup recovery=%d, want 0", got)
	}
}

func TestTransformColumnsNestedCloseRetriesEveryCleanupOwner(t *testing.T) {
	outerContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	innerContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	outerWorkingSet := injectWorkingSetReleaseFailure(t, outerContext)
	innerWorkingSet := injectWorkingSetReleaseFailure(t, innerContext)
	childFailure := errors.New("P10-1992 nested TransformColumns child cleanup failure")
	child := &p101991TransformCloseRetryChild{pending: true, failure: childFailure}

	inner := &transformColumnsTableIterator{
		inner:      child,
		workingSet: innerWorkingSet,
	}
	outer := &transformColumnsTableIterator{
		inner:      inner,
		workingSet: outerWorkingSet,
	}

	firstErr := outer.Close()
	if firstErr == nil || !errors.Is(firstErr, childFailure) {
		t.Fatalf("first nested Close=%v, want child cleanup failure", firstErr)
	}
	if outer.workingSet != outerWorkingSet || outer.inner != inner ||
		inner.workingSet != innerWorkingSet || inner.inner != child ||
		!outer.tableIteratorCleanupPending() || !inner.tableIteratorCleanupPending() {
		t.Fatalf("first Close lost nested ownership: outer=(%p,%v) inner=(%p,%v)",
			outer.workingSet, outer.inner, inner.workingSet, inner.inner)
	}

	// Each wrapper owns a separate evaluation-context reservation. Repair both
	// ledgers, then retry from the outside; every layer must release exactly its
	// own reservation and the child must be retried without being detached early.
	repairWorkingSetReleaseFailure(t, outerContext)
	repairWorkingSetReleaseFailure(t, innerContext)
	secondErr := outer.Close()
	if secondErr != nil {
		t.Fatalf("second nested Close=%v, want nil after child recovery", secondErr)
	}
	if outer.workingSet != nil || outer.inner != nil ||
		inner.workingSet != nil || inner.inner != nil ||
		outer.tableIteratorCleanupPending() || inner.tableIteratorCleanupPending() {
		t.Fatalf("retry left nested cleanup pending: outer=(%p,%v) inner=(%p,%v)",
			outer.workingSet, outer.inner, inner.workingSet, inner.inner)
	}
	if child.calls != 2 {
		t.Fatalf("child Close calls=%d, want exactly 2", child.calls)
	}
	if err := outer.Close(); err != nil {
		t.Fatalf("idempotent nested Close=%v, want nil", err)
	}
	if child.calls != 2 {
		t.Fatalf("idempotent nested Close replayed child callback: calls=%d", child.calls)
	}
	if got := outerContext.BytesConsumed(); got != 0 {
		t.Fatalf("outer context bytes after retry=%d, want 0", got)
	}
	if got := innerContext.BytesConsumed(); got != 0 {
		t.Fatalf("inner context bytes after retry=%d, want 0", got)
	}
}

type p102013TransformCloseChild struct {
	calls             int
	pending           bool
	failuresRemaining int
	failure           error
}

func (it *p102013TransformCloseChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p102013TransformCloseChild) Close() error {
	it.calls++
	if it.failuresRemaining > 0 {
		it.failuresRemaining--
		return it.failure
	}
	it.pending = false
	return nil
}

func (it *p102013TransformCloseChild) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2013 verifies TransformRows' shared transform iterator retains its
// working-set and child owners independently across phased Close retries.
func TestTransformTableIteratorRecoversWorkingSetAndChildInPhases(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	childFailure := errors.New("P10-2013 child cleanup pending")
	child := &p102013TransformCloseChild{
		pending:           true,
		failuresRemaining: 2,
		failure:           childFailure,
	}
	iterator := &transformTableIterator{
		inner:      child,
		label:      "P10-2013 transform",
		workingSet: workingSet,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, childFailure) ||
		!strings.Contains(firstErr.Error(), "working set close cleanup") {
		t.Fatalf("first Close=%v, want both owner failures", firstErr)
	}
	if iterator.workingSet != workingSet || iterator.inner != child ||
		!iterator.tableIteratorCleanupPending() || child.calls != 1 {
		t.Fatal("first Close lost independent working-set or child ownership")
	}

	repairWorkingSetReleaseFailure(t, ctx)
	secondErr := iterator.Close()
	if !errors.Is(secondErr, childFailure) {
		t.Fatalf("second Close=%v, want remaining child failure", secondErr)
	}
	if strings.Contains(secondErr.Error(), "working set close cleanup") {
		t.Fatalf("repaired working-set diagnostic remains stale: %v", secondErr)
	}
	if iterator.workingSet != nil || iterator.inner != child ||
		!iterator.tableIteratorCleanupPending() || child.calls != 2 || !child.pending {
		t.Fatal("second Close did not release only the completed owner")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close after child recovery=%v, want nil", err)
	}
	if iterator.inner != nil || iterator.workingSet != nil ||
		iterator.tableIteratorCleanupPending() || child.calls != 3 || child.pending {
		t.Fatal("third Close did not finish all cleanup owners")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v, want nil", err)
	}
	if child.calls != 3 {
		t.Fatalf("idempotent Close replayed child callback: calls=%d", child.calls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after phased cleanup=%d, want 0", got)
	}
}


func TestTransformColumnsClosedNextPreservesPendingChildCleanupDiagnostic(t *testing.T) {
	childFailure := errors.New("P10-2259 TransformColumns pending child cleanup")
	child := &p101991TransformCloseRetryChild{pending: true, failure: childFailure}
	iterator := &transformColumnsTableIterator{inner: child}

	if err := iterator.Close(); !errors.Is(err, childFailure) {
		t.Fatalf("first Close=%v, want pending child cleanup error", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, childFailure) {
		t.Fatalf("closed Next=(ok=%t, err=%v), want pending cleanup diagnostic", ok, err)
	}
	if child.calls != 1 || iterator.inner != child {
		t.Fatalf("closed Next changed cleanup ownership: calls=%d inner=%v", child.calls, iterator.inner)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful cleanup", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("closed Next after cleanup=(ok=%t, err=%v), want clean EOF", ok, err)
	}
	if child.calls != 2 || iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatalf("cleanup recovery calls=%d inner=%v pending=%t, want 2/nil/false",
			child.calls, iterator.inner, iterator.tableIteratorCleanupPending())
	}
}


func TestTransformColumnsClosePreservesPendingResultReleaseFailure(t *testing.T) {
	pendingContext := NewEvaluationContextWithLimits(nil, 10, 256)
	workingContext := NewEvaluationContextWithLimits(nil, 10, 256)

	pendingReservation := newRetainedByteReservation(pendingContext)
	if err := pendingReservation.Reserve(64); err != nil {
		t.Fatalf("reserve pending output: %v", err)
	}
	if !pendingContext.releaseBytes(64) {
		t.Fatal("failed to create pending-output accounting mismatch")
	}

	workingSet := newTableWorkingSet(workingContext)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatalf("reserve working set: %v", err)
	}
	iterator := &transformColumnsTableIterator{
		workingSet:               workingSet,
		pendingResult:            mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		hasPendingResult:         true,
		pendingResultReservation: pendingReservation,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "pending output record release") {
		t.Fatalf("first Close error = %v, want pending output release failure", firstErr)
	}
	if iterator.pendingResultReservation != pendingReservation {
		t.Fatal("failed pending-output reservation was discarded")
	}
	if iterator.workingSet != nil {
		t.Fatal("successfully released working set remains attached")
	}
	if iterator.pendingResultReleaseErr == nil {
		t.Fatal("pending-output cleanup error was cleared by working-set cleanup")
	}

	if err := pendingContext.consumeBytes(64); err != nil {
		t.Fatalf("repair pending-output ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close = %v, want successful cleanup", err)
	}
	if iterator.pendingResultReservation != nil || iterator.pendingResultReleaseErr != nil {
		t.Fatal("pending-output cleanup owner or diagnostic remains after retry")
	}
	if got := pendingContext.BytesConsumed(); got != 0 {
		t.Fatalf("pending context bytes after retry = %d, want 0", got)
	}
	if got := workingContext.BytesConsumed(); got != 0 {
		t.Fatalf("working context bytes after close = %d, want 0", got)
	}
}
