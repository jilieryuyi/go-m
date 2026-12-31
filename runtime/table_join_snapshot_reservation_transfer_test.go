package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// P10-988: a completed right-side snapshot is retained after a transient
// build-key failure. Its reservation must follow that snapshot when a retry
// uses a different EvaluationContext.
func TestStreamJoinBuildSnapshotReservationTransfersAcrossRetry(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	keyCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			cancel()
			return NumberFromInt64(7), nil
		})},
	})
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows: []Value{rightRow},
	}
	iterator := &streamJoinIterator{
		left: &sliceTableIterator{},
		right: right,
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		kind: JoinKindInner,
	}

	first := NewEvaluationContextWithContext(host)
	if err := iterator.initialize(first); !errors.Is(err, context.Canceled) {
		t.Fatalf("initialization error=%v, want context.Canceled", err)
	}
	reservation := iterator.materializedRightReservation
	if reservation == nil || reservation.Bytes() == 0 || reservation.Context() != first {
		t.Fatal("completed snapshot reservation was not retained by the first context")
	}
	snapshotBytes := reservation.Bytes()
	if got := first.BytesConsumed(); got != snapshotBytes {
		t.Fatalf("first context bytes=%d, want snapshot reservation %d", got, snapshotBytes)
	}
	if iterator.initialized || iterator.materializedRight == nil {
		t.Fatal("transient index failure must retain only the completed snapshot")
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, snapshotBytes-1)
	if err := iterator.initialize(tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry error=%v, want ErrEvaluationByteLimit", err)
	}
	if reservation.Context() != first || reservation.Bytes() != snapshotBytes {
		t.Fatal("failed snapshot transfer changed reservation ownership")
	}
	if first.BytesConsumed() != snapshotBytes || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("failed transfer charges old/new=%d/%d, want %d/0",
			first.BytesConsumed(), tooSmall.BytesConsumed(), snapshotBytes)
	}

	retry := NewEvaluationContext()
	if err := iterator.initialize(retry); err != nil {
		t.Fatalf("healthy retry initialization: %v", err)
	}
	if reservation.Context() != retry {
		t.Fatal("snapshot reservation did not transfer to retry context")
	}
	if first.BytesConsumed() != 0 || retry.BytesConsumed() <= snapshotBytes {
		t.Fatalf("successful transfer charges old/new=%d/%d, want 0 and snapshot plus index",
			first.BytesConsumed(), retry.BytesConsumed())
	}
	if keyCalls != 1 {
		t.Fatalf("right key evaluations=%d, want 1 (completed key must not be replayed)", keyCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if first.BytesConsumed() != 0 || retry.BytesConsumed() != 0 {
		t.Fatalf("charges after Close old/new=%d/%d, want 0/0",
			first.BytesConsumed(), retry.BytesConsumed())
	}
}


// P10-1970: initialize is an internal entry point as well as part of Next.
// It must not transfer an already-retained snapshot into a context that was
// canceled before initialization began.
func TestStreamJoinInitializeDoesNotTransferSnapshotToCanceledContext(t *testing.T) {
	owner := NewEvaluationContext()
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(48); err != nil {
		t.Fatalf("Reserve snapshot: %v", err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := NewEvaluationContextWithContext(host)
	snapshot := &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	}}
	iterator := &streamJoinIterator{
		materializedRight: snapshot,
		materializedRightReservation: reservation,
		left: &sliceTableIterator{},
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		kind: JoinKindInner,
	}
	if err := iterator.initialize(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("initialize error=%v, want context.Canceled", err)
	}
	if reservation.Context() != owner || reservation.Bytes() != 48 {
		t.Fatalf("snapshot owner=%p bytes=%d, want original owner/48", reservation.Context(), reservation.Bytes())
	}
	if owner.BytesConsumed() != 48 || canceled.BytesConsumed() != 0 {
		t.Fatalf("balances after canceled initialize: owner=%d canceled=%d, want 48/0",
			owner.BytesConsumed(), canceled.BytesConsumed())
	}
	if iterator.initialized || iterator.indexReservation != nil || iterator.matchTrackingReservation != nil {
		t.Fatal("canceled initialize published index or match-tracking state")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if owner.BytesConsumed() != 0 || reservation.Context() != nil {
		t.Fatalf("Close did not release original snapshot owner: bytes=%d owner=%p",
			owner.BytesConsumed(), reservation.Context())
	}
}


// cancelOnSecondErrContext makes cancellation deterministic at the
// post-transfer checkpoint: the preflight check succeeds, then the context
// becomes canceled before initialize can publish its index.
type cancelOnSecondErrContext struct {
	context.Context
	cancel context.CancelFunc
	checks int
}

func (ctx *cancelOnSecondErrContext) Err() error {
	ctx.checks++
	if ctx.checks == 1 {
		ctx.cancel()
		return nil
	}
	return ctx.Context.Err()
}

// P10-1971: a cancellation racing a successful snapshot transfer must leave
// the retained snapshot retryable and releaseable by its current owner.
func TestStreamJoinInitializeCancellationAfterSnapshotTransferKeepsRetryableOwnership(t *testing.T) {
	owner := NewEvaluationContext()
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(48); err != nil {
		t.Fatalf("Reserve snapshot: %v", err)
	}

	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	raceContext := &cancelOnSecondErrContext{Context: host, cancel: cancel}
	canceled := NewEvaluationContextWithContext(raceContext)
	snapshot := &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	}}
	iterator := &streamJoinIterator{
		materializedRight: snapshot,
		materializedRightReservation: reservation,
		left: &sliceTableIterator{},
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		kind: JoinKindInner,
	}

	if err := iterator.initialize(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("initialize error=%v, want context.Canceled", err)
	}
	if raceContext.checks != 2 {
		t.Fatalf("host cancellation checks=%d, want preflight and post-transfer checks", raceContext.checks)
	}
	if reservation.Context() != canceled || reservation.Bytes() != 48 {
		t.Fatalf("snapshot owner=%p bytes=%d, want canceled context/48 after transfer", reservation.Context(), reservation.Bytes())
	}
	if owner.BytesConsumed() != 0 || canceled.BytesConsumed() != 48 {
		t.Fatalf("balances after raced cancellation: old=%d new=%d, want 0/48",
			owner.BytesConsumed(), canceled.BytesConsumed())
	}
	if iterator.initialized || iterator.indexReservation != nil || iterator.matchTrackingReservation != nil {
		t.Fatal("cancellation after transfer published partial Join index state")
	}

	retry := NewEvaluationContext()
	if err := iterator.initialize(retry); err != nil {
		t.Fatalf("healthy retry initialization: %v", err)
	}
	if reservation.Context() != retry || canceled.BytesConsumed() != 0 || retry.BytesConsumed() <= 48 {
		t.Fatalf("retry ownership/balances: owner=%p canceled=%d retry=%d; want retry owner, 0, and snapshot plus index",
			reservation.Context(), canceled.BytesConsumed(), retry.BytesConsumed())
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if owner.BytesConsumed() != 0 || canceled.BytesConsumed() != 0 || retry.BytesConsumed() != 0 {
		t.Fatalf("balances after Close: old=%d canceled=%d retry=%d, want all zero",
			owner.BytesConsumed(), canceled.BytesConsumed(), retry.BytesConsumed())
	}
}


// P10-2331: a canceled build retains its completed right-side snapshot.
// If explicit Close cannot refund that snapshot's reservation, the Join must
// keep the reservation owner reachable and retry the refund on a later Close.
func TestStreamJoinCloseRetriesCanceledBuildSnapshotRefund(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			cancel()
			return NumberFromInt64(7), nil
		})},
	})
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows:    []Value{rightRow},
	}
	iterator := &streamJoinIterator{
		left:      &sliceTableIterator{},
		right:     right,
		leftKeys:  []string{"id"},
		rightKeys: []string{"key"},
		kind:      JoinKindInner,
	}
	first := NewEvaluationContextWithContext(host)
	if err := iterator.initialize(first); !errors.Is(err, context.Canceled) {
		t.Fatalf("initialize error=%v, want context.Canceled", err)
	}
	reservation := iterator.materializedRightReservation
	snapshot := iterator.materializedRight
	if reservation == nil || snapshot == nil || reservation.Bytes() == 0 {
		t.Fatal("canceled build did not retain its completed snapshot and reservation")
	}
	// Move the completed snapshot charge to a healthy accounting context.
	// The build callback canceled the original host context; using that same
	// context to repair the deliberately corrupted ledger would itself fail
	// admission with context.Canceled and obscure the Close retry behavior.
	repair := NewEvaluationContext()
	if err := reservation.Transfer(repair); err != nil {
		t.Fatalf("transfer snapshot reservation to repair context: %v", err)
	}
	retainedBytes := reservation.Bytes()
	if !repair.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject snapshot reservation accounting inconsistency")
	}

	firstCloseErr := iterator.Close()
	if firstCloseErr == nil || !strings.Contains(firstCloseErr.Error(), "build snapshot reservation release") {
		t.Fatalf("first Close=%v, want build snapshot refund error", firstCloseErr)
	}
	if iterator.materializedRightReservation != reservation || reservation.Context() != repair {
		t.Fatal("failed Close lost snapshot reservation ownership")
	}
	if iterator.materializedRight != nil {
		t.Fatal("Close retained the completed snapshot after dropping its data references")
	}
	if err := repair.consumeBytes(retainedBytes); err != nil {
		t.Fatalf("repair snapshot reservation ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful snapshot refund", err)
	}
	if iterator.materializedRightReservation != nil || reservation.Bytes() != 0 {
		t.Fatal("successful Close retry left snapshot reservation attached")
	}
	if got := repair.BytesConsumed(); got != 0 {
		t.Fatalf("snapshot repair context retains %d bytes after retry, want 0", got)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("canceled build context retains %d bytes after transfer, want 0", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
}
