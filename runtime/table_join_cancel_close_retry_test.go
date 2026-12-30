package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type p8210CancelBuildIterator struct {
	row        Value
	cancel     context.CancelFunc
	nextCalls  int
	closeCalls int
	closeErr   error
}

func (it *p8210CancelBuildIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8210CancelBuildIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p8210CancelBuildIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinRetriesBuildAfterCancellationAndCloseFailure(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	readRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})
	closeFailure := errors.New("canceled build iterator close failed")
	firstSource := &p8210CancelBuildIterator{
		row:      readRow,
		cancel:   cancel,
		closeErr: closeFailure,
	}
	factoryCalls := 0
	right, err := NewLazyTable([]TableColumn{{Name: "key"}}, func() (TableRowIterator, error) {
		factoryCalls++
		if factoryCalls == 1 {
			return firstSource, nil
		}
		return &sliceTableIterator{rows: []Value{readRow}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	joinedIterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	iterator, ok := unwrapValidatingTableIterator(joinedIterator).(*streamJoinIterator)
	if !ok {
		t.Fatalf("joined iterator type = %T, want *streamJoinIterator", joinedIterator)
	}

	firstCtx := NewEvaluationContextWithContext(host)
	_, firstOK, firstErr := joinedIterator.Next(firstCtx)
	if firstOK || !errors.Is(firstErr, context.Canceled) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("canceled build Next = (ok=%t, err=%v), want cancellation and source Close failure", firstOK, firstErr)
	}
	if iterator.closed {
		t.Fatal("Join became terminal after transient cancellation plus cleanup failure")
	}
	if firstSource.nextCalls != 1 || firstSource.closeCalls != 1 {
		t.Fatalf("first build source calls Next=%d Close=%d, want 1/1", firstSource.nextCalls, firstSource.closeCalls)
	}
	if firstCtx.BytesConsumed() != 0 {
		t.Fatalf("canceled build retained %d bytes, want reservation rollback", firstCtx.BytesConsumed())
	}

	retryCtx := NewEvaluationContext()
	row, retryOK, retryErr := joinedIterator.Next(retryCtx)
	if retryErr != nil || !retryOK {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want joined row", retryOK, retryErr)
	}
	id, found, err := row.FieldWithContext("id", retryCtx)
	if err != nil || !found || id.String() != "7" {
		t.Fatalf("joined id = (%v, found=%t, err=%v), want 7", id, found, err)
	}
	if factoryCalls != 2 {
		t.Fatalf("build iterator factory calls = %d, want retry to reopen source exactly once", factoryCalls)
	}
	requireJoinCloseRefund(t, retryCtx, joinedIterator)
}

type p8211CancelProbeIterator struct {
	row          Value
	cancel       context.CancelFunc
	nextCalls    int
	closeCalls   int
	closeErr     error
	pendingClose bool
}

func (it *p8211CancelProbeIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8211CancelProbeIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.closeErr
	}
	if it.pendingClose {
		return nil
	}
	return it.closeErr
}

func (it *p8211CancelProbeIterator) tableIteratorCleanupPending() bool {
	return it.pendingClose && it.closeCalls == 1
}

func TestStreamJoinRetriesProbeRowAfterCancellationWithoutRefetch(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	probeRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	buildRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(11)})
	probeSource := &p8211CancelProbeIterator{row: probeRow, cancel: cancel}
	probeFactoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		probeFactoryCalls++
		return probeSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{buildRow})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	joinedIterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	iterator, ok := unwrapValidatingTableIterator(joinedIterator).(*streamJoinIterator)
	if !ok {
		t.Fatalf("joined iterator type = %T, want *streamJoinIterator", joinedIterator)
	}

	firstCtx := NewEvaluationContextWithContext(host)
	_, firstOK, firstErr := joinedIterator.Next(firstCtx)
	if firstOK || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first probe Next = (ok=%t, err=%v), want cancellation", firstOK, firstErr)
	}
	if iterator.closed {
		t.Fatal("Join became terminal after transient probe cancellation")
	}
	if probeSource.nextCalls != 1 || probeSource.closeCalls != 0 {
		t.Fatalf("probe calls after cancellation: Next=%d Close=%d, want 1/0",
			probeSource.nextCalls, probeSource.closeCalls)
	}

	retryCtx := NewEvaluationContext()
	row, retryOK, retryErr := joinedIterator.Next(retryCtx)
	if retryErr != nil || !retryOK {
		t.Fatalf("probe retry = (ok=%t, err=%v), want joined row", retryOK, retryErr)
	}
	id, found, err := row.FieldWithContext("id", retryCtx)
	if err != nil || !found || id.String() != "11" {
		t.Fatalf("joined id = (%v, found=%t, err=%v), want 11", id, found, err)
	}
	if probeSource.nextCalls != 1 || probeSource.closeCalls != 0 || probeFactoryCalls != 1 {
		t.Fatalf("probe source was refetched/reopened: Next=%d Close=%d factory=%d, want 1/0/1",
			probeSource.nextCalls, probeSource.closeCalls, probeFactoryCalls)
	}

	_, eofOK, eofErr := joinedIterator.Next(retryCtx)
	if eofOK || eofErr != nil {
		t.Fatalf("terminal probe Next = (ok=%t, err=%v), want clean EOF", eofOK, eofErr)
	}
	if probeSource.nextCalls != 2 || probeSource.closeCalls != 1 {
		t.Fatalf("probe source terminal calls: Next=%d Close=%d, want 2/1",
			probeSource.nextCalls, probeSource.closeCalls)
	}
}

func TestStreamJoinRetriesProbeKeyCancellationAndPreservesLazyOutput(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	var keyCalls, payloadCalls int
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			cancel()
			return NumberFromInt64(23), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("retained"), nil
		})},
	})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(23)})
	key, hashable, err := tableRowKey(rightRow, []string{"key"}, NewEvaluationContext())
	if err != nil || !hashable {
		t.Fatalf("right key hashable=%t err=%v", hashable, err)
	}
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left:        source,
		leftKeys:    []string{"id"},
		rightKeys:   []string{"key"},
		kind:        JoinKindInner,
		initialized: true,
		leftColumns: []TableColumn{{Name: "id"}, {Name: "payload"}},
		rightRows:   &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{rightRow}},
		buckets:     map[string][]int{key: {0}},
		hashable:    true,
	}

	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("probe-key cancellation = (ok=%t, err=%v), want cancellation", ok, got)
	}
	if !iterator.haveLeft || !iterator.leftKeyPending || iterator.candidateIndex != 0 {
		t.Fatalf("checkpoint after key cancellation: haveLeft=%t keyPending=%t candidate=%d",
			iterator.haveLeft, iterator.leftKeyPending, iterator.candidateIndex)
	}

	// Join deliberately preserves lazy payload thunks in its output. The
	// payload callback must not run while constructing/publishing the joined
	// row; only the key dependency is evaluated by the Join itself.
	ctx := NewEvaluationContext()
	row, ok, got := iterator.Next(ctx)
	if got != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want retained joined row", ok, got)
	}
	if keyCalls != 1 || payloadCalls != 0 || source.nextCalls != 1 {
		t.Fatalf("evaluations/pulls before payload access: key=%d payload=%d pulls=%d, want 1/0/1",
			keyCalls, payloadCalls, source.nextCalls)
	}
	if iterator.candidateIndex != 1 || !iterator.matched {
		t.Fatalf("successful output state: candidate=%d matched=%t, want 1/true", iterator.candidateIndex, iterator.matched)
	}
	value, found, fieldErr := row.FieldWithContext("payload", ctx)
	if fieldErr != nil || !found || value.String() != `"retained"` || payloadCalls != 1 {
		t.Fatalf("lazy payload=(%v, found=%t, err=%v), calls=%d; want retained/1",
			value, found, fieldErr, payloadCalls)
	}
	if keyCalls != 1 || payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("payload access repeated Join work: key=%d payload=%d pulls=%d, want 1/1/1",
			keyCalls, payloadCalls, source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestStreamLeftOuterJoinRetriesUnmatchedOutputAfterCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	keyCalls := 0
	payloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			cancel()
			return NumberFromInt64(1), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("left-only"), nil
		})},
	})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)})
	iterator := &streamJoinIterator{
		left:     &sliceTableIterator{rows: []Value{leftRow}},
		leftKeys: []string{"id"}, rightKeys: []string{"key"},
		kind:        JoinKindLeftOuter,
		leftColumns: []TableColumn{{Name: "id"}, {Name: "payload"}},
		initialized: true,
		rightRows:   &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{rightRow}},
		buckets:     map[string][]int{},
		hashable:    true,
	}

	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("left-outer unmatched construction = (ok=%t, err=%v), want cancellation", ok, got)
	}
	if !iterator.haveLeft || !iterator.leftKeyPending || iterator.hasPendingOutput || iterator.matched {
		t.Fatalf("left-outer checkpoint: haveLeft=%t keyPending=%t pending=%t matched=%t",
			iterator.haveLeft, iterator.leftKeyPending, iterator.hasPendingOutput, iterator.matched)
	}
	if keyCalls != 1 || payloadCalls != 0 || iterator.candidateIndex != 0 {
		t.Fatalf("left-outer work: key=%d payload=%d candidate=%d, want 1/0/0",
			keyCalls, payloadCalls, iterator.candidateIndex)
	}

	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("left-outer retry = (ok=%t, err=%v), want unmatched row", ok, got)
	}
	rightKey, found, err := row.FieldWithContext("key", NewEvaluationContext())
	if err != nil || !found || rightKey.Kind() != KindNull {
		t.Fatalf("right key=(%v, found=%t, err=%v), want null", rightKey, found, err)
	}
	if keyCalls != 1 || payloadCalls != 0 || iterator.haveLeft || iterator.leftKeyPending || iterator.hasPendingOutput {
		t.Fatalf("left-outer retry duplicated work or retained state: key=%d payload=%d haveLeft=%t keyPending=%t pending=%t",
			keyCalls, payloadCalls, iterator.haveLeft, iterator.leftKeyPending, iterator.hasPendingOutput)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || payload.String() != `"left-only"` || payloadCalls != 1 {
		t.Fatalf("lazy left payload=(%v, found=%t, err=%v), calls=%d; want left-only/1",
			payload, found, err, payloadCalls)
	}
	_ = iterator.Close()
}

func TestStreamRightOuterJoinPreservesLazyUnmatchedTailAfterNext(t *testing.T) {
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("right-only"), nil
		})},
	})
	iterator := &streamJoinIterator{
		left:         &sliceTableIterator{},
		kind:         JoinKindRightOuter,
		leftColumns:  []TableColumn{{Name: "id"}},
		initialized:  true,
		rightRows:    &Table{columns: []TableColumn{{Name: "key"}, {Name: "payload"}}, rows: []Value{rightRow}},
		trackRight:   true,
		rightMatched: []bool{false},
	}

	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("right-tail Next=(ok=%t, err=%v), want unmatched row", ok, got)
	}
	if payloadCalls != 0 || iterator.rightTailIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("right-tail publication eagerly evaluated lazy payload or retained state: calls=%d tail=%d pending=%t",
			payloadCalls, iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	key, found, err := row.FieldWithContext("key", NewEvaluationContext())
	if err != nil || !found || key.String() != "9" {
		t.Fatalf("right key=(%v, found=%t, err=%v), want 9", key, found, err)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || payload.String() != `"right-only"` || payloadCalls != 1 {
		t.Fatalf("right payload=(%v, found=%t, err=%v), calls=%d; want right-only/1",
			payload, found, err, payloadCalls)
	}
	_ = iterator.Close()
}

// P10-2332: after a right-tail row is published, match-bitmap refund failure
// remains retryable independently from the caller-owned output reservation.
func TestStreamJoinRetriesMatchTrackingRefundAfterRightTailPublication(t *testing.T) {
	matchOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	// Keep two independent reservations on the owner. Remove the aggregate
	// charge for the snapshot only, so its refund succeeds at the tail commit
	// while the following match-bitmap refund exposes the intended deficit.
	snapshotReservation := newRetainedByteReservation(matchOwner)
	if err := snapshotReservation.Reserve(16); err != nil {
		t.Fatalf("reserve build snapshot: %v", err)
	}
	matchReservation := newRetainedByteReservation(matchOwner)
	if err := matchReservation.Reserve(16); err != nil {
		t.Fatalf("reserve match bitmap: %v", err)
	}
	rightRow := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(9)},
		RecordField{Name: "payload", Value: TextValue("right-tail")},
	)
	iterator := &streamJoinIterator{
		kind: JoinKindRightOuter,
		initialized: true,
		leftDone: true,
		leftColumns: []TableColumn{{Name: "id"}},
		rightRows: &Table{columns: []TableColumn{{Name: "key"}, {Name: "payload"}}, rows: []Value{rightRow}},
		trackRight: true,
		rightMatched: []bool{false},
		materializedRightReservation: snapshotReservation,
		matchTrackingReservation: matchReservation,
	}
	// Inject the ledger deficit before publishing the final tail row:
	// commitRightTailRow is now the first owner that attempts this refund.
	if !matchOwner.releaseBytes(16) {
		t.Fatal("failed to inject match bitmap refund accounting inconsistency")
	}

	outputOwner := NewEvaluationContext()
	row, ok, err := iterator.Next(outputOwner)
	if err != nil || !ok {
		t.Fatalf("right-tail Next=(ok=%t, err=%v), want published unmatched row", ok, err)
	}
	if value, found, fieldErr := row.FieldWithContext("payload", outputOwner); fieldErr != nil || !found || value.String() != `"right-tail"` {
		t.Fatalf("right-tail payload=(%v, found=%t, err=%v), want right-tail", value, found, fieldErr)
	}
	if iterator.rightTailIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("right-tail commit state: tail=%d pending=%t, want 1/false",
			iterator.rightTailIndex, iterator.hasPendingOutput)
	}

	firstCloseErr := iterator.Close()
	if firstCloseErr == nil || !strings.Contains(firstCloseErr.Error(), "join match tracking reservation release") {
		t.Fatalf("first Close=%v, want match-tracking refund error", firstCloseErr)
	}
	if iterator.matchTrackingReservation != matchReservation || matchReservation.Bytes() != 16 {
		t.Fatal("failed Close lost the match-tracking reservation owner")
	}
	if iterator.publishedOutputReservation != nil || outputOwner.BytesConsumed() == 0 {
		t.Fatalf("published output ownership was not detached to caller: reservation=%p bytes=%d",
			iterator.publishedOutputReservation, outputOwner.BytesConsumed())
	}

	if err := matchOwner.consumeBytes(16); err != nil {
		t.Fatalf("repair match bitmap accounting: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful match-tracking refund", err)
	}
	if iterator.matchTrackingReservation != nil || matchReservation.Bytes() != 0 || matchOwner.BytesConsumed() != 0 {
		t.Fatal("successful retry left match-tracking reservation charged or attached")
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("Join Close refunded caller-owned published output")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
}

type p8212OwnedProbeReleaseRetryIterator struct {
	closeCalls   int
	releaseCalls int
	releaseErr   error
	closeErr     error
	pendingClose bool
}

func (it *p8212OwnedProbeReleaseRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p8212OwnedProbeReleaseRetryIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.closeErr
	}
	return nil
}

func (it *p8212OwnedProbeReleaseRetryIterator) tableIteratorCleanupPending() bool {
	return it.pendingClose && it.closeCalls == 1
}

func (it *p8212OwnedProbeReleaseRetryIterator) releasePublishedRowReservation() error {
	it.releaseCalls++
	if it.releaseCalls == 1 {
		return it.releaseErr
	}
	return nil
}

// P10-3434: Join attempts independent child cleanup even when returning its
// published-row reservation fails. It retains the child handle for the refund
// retry, but must not invoke the already-completed child Close a second time.
func TestStreamJoinRetriesOwnedProbeRowReleaseBeforeChildClose(t *testing.T) {
	releaseFailure := errors.New("probe published row refund failed")
	probe := &p8212OwnedProbeReleaseRetryIterator{releaseErr: releaseFailure}
	iterator := &streamJoinIterator{
		left:          probe,
		leftRowOwned:  true,
		initialized:   true,
		kind:          JoinKindInner,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, releaseFailure) {
		t.Fatalf("first Close=%v, want probe row release failure", firstErr)
	}
	if !iterator.leftRowOwned || iterator.left != probe {
		t.Fatal("failed probe row release discarded the retained owner")
	}
	if probe.releaseCalls != 1 || probe.closeCalls != 1 {
		t.Fatalf("first cleanup calls release=%d Close=%d, want 1/1",
			probe.releaseCalls, probe.closeCalls)
	}
	if state := TableRowIterator(iterator).(tableIteratorCleanupState); !state.tableIteratorCleanupPending() {
		t.Fatal("Join did not report pending probe-row release")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful release and child cleanup", err)
	}
	if iterator.leftRowOwned || iterator.left != nil {
		t.Fatal("successful retry retained probe ownership")
	}
	if probe.releaseCalls != 2 || probe.closeCalls != 1 {
		t.Fatalf("retry cleanup calls release=%d Close=%d, want release retry without repeating child Close (2/1)",
			probe.releaseCalls, probe.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close=%v, want idempotent success", err)
	}
	if probe.releaseCalls != 2 || probe.closeCalls != 1 {
		t.Fatalf("repeated Close replayed cleanup: release=%d Close=%d, want 2/1",
			probe.releaseCalls, probe.closeCalls)
	}
}

// A non-retryable child Close error completes child ownership even when the
// independently owned probe-row refund still needs a later retry. The error
// remains diagnostic, but the child Close must not be replayed.
func TestStreamJoinRetainsCompletedChildCloseErrorAcrossProbeRefundRetry(t *testing.T) {
	releaseFailure := errors.New("probe published row refund failed")
	childCloseFailure := errors.New("probe child close failed")
	probe := &p8212OwnedProbeReleaseRetryIterator{
		releaseErr: releaseFailure,
		closeErr: childCloseFailure,
	}
	iterator := &streamJoinIterator{
		left: probe, leftRowOwned: true, initialized: true, kind: JoinKindInner,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, releaseFailure) || !errors.Is(firstErr, childCloseFailure) {
		t.Fatalf("first Close=%v, want both refund and completed child Close diagnostics", firstErr)
	}
	if !iterator.leftRowOwned || iterator.left != probe || !iterator.leftCloseComplete {
		t.Fatal("failed refund did not retain the completed child handle and state")
	}
	if probe.releaseCalls != 1 || probe.closeCalls != 1 {
		t.Fatalf("first cleanup calls release=%d Close=%d, want 1/1", probe.releaseCalls, probe.closeCalls)
	}

	retryErr := iterator.Close()
	if !errors.Is(retryErr, childCloseFailure) || errors.Is(retryErr, releaseFailure) {
		t.Fatalf("refund retry Close=%v, want only the persistent child Close diagnostic", retryErr)
	}
	if iterator.leftRowOwned || iterator.left != nil {
		t.Fatal("successful refund retry retained the completed child handle")
	}
	if probe.releaseCalls != 2 || probe.closeCalls != 1 {
		t.Fatalf("retry cleanup calls release=%d Close=%d, want 2/1", probe.releaseCalls, probe.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, childCloseFailure) {
		t.Fatalf("repeated Close=%v, want stable child Close diagnostic", err)
	}
	if probe.releaseCalls != 2 || probe.closeCalls != 1 {
		t.Fatalf("repeated Close replayed cleanup: release=%d Close=%d, want 2/1", probe.releaseCalls, probe.closeCalls)
	}
}

// If child Close itself remains retryable, Join must keep its child handle
// independently of the probe-row refund and retry both obligations exactly once.
func TestStreamJoinRetriesPendingChildCloseAlongsideProbeRefund(t *testing.T) {
	releaseFailure := errors.New("probe published row refund failed")
	childCloseFailure := errors.New("probe child close temporarily failed")
	probe := &p8212OwnedProbeReleaseRetryIterator{
		releaseErr: releaseFailure,
		closeErr: childCloseFailure,
		pendingClose: true,
	}
	iterator := &streamJoinIterator{
		left: probe, leftRowOwned: true, initialized: true, kind: JoinKindInner,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, releaseFailure) || !errors.Is(firstErr, childCloseFailure) {
		t.Fatalf("first Close=%v, want both independent cleanup failures", firstErr)
	}
	if !iterator.leftRowOwned || iterator.left != probe || iterator.leftCloseComplete {
		t.Fatal("first Close lost retryable child or probe-row ownership")
	}
	if probe.releaseCalls != 1 || probe.closeCalls != 1 {
		t.Fatalf("first cleanup calls release=%d Close=%d, want 1/1", probe.releaseCalls, probe.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want both cleanup obligations completed", err)
	}
	if iterator.leftRowOwned || iterator.left != nil || !iterator.leftCloseComplete {
		t.Fatal("successful retry retained child or probe-row ownership")
	}
	if probe.releaseCalls != 2 || probe.closeCalls != 2 {
		t.Fatalf("retry cleanup calls release=%d Close=%d, want 2/2", probe.releaseCalls, probe.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close=%v, want idempotent success", err)
	}
	if probe.releaseCalls != 2 || probe.closeCalls != 2 {
		t.Fatalf("repeated Close replayed cleanup: release=%d Close=%d, want 2/2", probe.releaseCalls, probe.closeCalls)
	}
}


// A completed probe Close failure after a cancellation retry is diagnostic,
// not pending cleanup: Join must surface it once and must not reopen or re-close
// the exhausted probe source.
func TestStreamJoinReportsCompletedProbeCloseErrorAfterCancellationRetry(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	probeRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	buildRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(11)})
	closeFailure := errors.New("probe close failed after cancellation retry")
	probeSource := &p8211CancelProbeIterator{
		row: probeRow, cancel: cancel, closeErr: closeFailure,
	}
	probeFactoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		probeFactoryCalls++
		return probeSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{buildRow})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	joinedIterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	firstCtx := NewEvaluationContextWithContext(host)
	if _, ok, got := joinedIterator.Next(firstCtx); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation", ok, got)
	}
	retryCtx := NewEvaluationContext()
	if _, ok, got := joinedIterator.Next(retryCtx); got != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want joined row", ok, got)
	}
	if probeSource.closeCalls != 0 {
		t.Fatalf("probe Close calls before EOF=%d, want 0", probeSource.closeCalls)
	}

	_, eofOK, eofErr := joinedIterator.Next(retryCtx)
	if eofOK || !errors.Is(eofErr, closeFailure) {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want completed probe Close diagnostic", eofOK, eofErr)
	}
	if probeSource.nextCalls != 2 || probeSource.closeCalls != 1 || probeFactoryCalls != 1 {
		t.Fatalf("probe calls Next=%d Close=%d factory=%d, want 2/1/1",
			probeSource.nextCalls, probeSource.closeCalls, probeFactoryCalls)
	}
	if _, ok, got := joinedIterator.Next(retryCtx); ok || !errors.Is(got, closeFailure) {
		t.Fatalf("closed Next=(ok=%t, err=%v), want stable Close diagnostic", ok, got)
	}
	if probeSource.closeCalls != 1 {
		t.Fatalf("closed Next repeated probe Close %d times, want exactly once", probeSource.closeCalls)
	}
}


// A retryable probe Close failure at EOF must remain pending across Next
// demands. After cancellation recovery and row publication, the first EOF
// demand reports cleanup-only failure; the next demand retries the child Close
// and then returns clean EOF without polling the source again.


func TestTableIteratorStableTerminalErrorTraversesConditionWrapper(t *testing.T) {
	want := errors.New("stable source terminal error")
	inner := &validatingTableIterator{terminalErr: want}
	wrapped := &conditionTableIterator{inner: inner}

	if got := tableIteratorStableTerminalError(wrapped); got != want {
		t.Fatalf("stable terminal error = %v, want original source error %v", got, want)
	}
}

func TestHasTableIteratorCloseAttemptedTraversesJoinPipelineWrappers(t *testing.T) {
	join := &streamJoinIterator{
		leftDone: true,
		leftCloseAttemptedFromNext: true,
		pendingChildErr: errors.New("probe close pending"),
	}
	wrappers := []struct {
		name string
		iterator TableRowIterator
	}{
		{name: "deferred", iterator: &deferredTableIterator{inner: join}},
		{name: "condition", iterator: &conditionTableIterator{inner: join}},
		{name: "transform columns", iterator: &transformColumnsTableIterator{inner: join}},
		{name: "expand list", iterator: &expandListColumnIterator{inner: join}},
		{name: "expand table outer", iterator: &expandTableColumnIterator{outer: join}},
		{name: "expand table nested", iterator: &expandTableColumnIterator{nested: join}},
		{name: "lazy group source", iterator: &groupLazyIterator{sourceIterator: join}},
		{name: "lazy group output", iterator: &groupLazyIterator{inner: join}},
		{name: "local group", iterator: &localGroupStreamingIterator{inner: join}},
		{name: "filter then project distinct", iterator: &filterThenProjectDistinctTableIterator{inner: join}},
		{name: "filter project distinct", iterator: &filterProjectDistinctTableIterator{inner: join}},
		{name: "project distinct", iterator: &projectDistinctTableIterator{inner: join}},
		{name: "distinct", iterator: &distinctTableIterator{inner: join}},
	}
	for _, test := range wrappers {
		t.Run(test.name, func(t *testing.T) {
			if !hasTableIteratorCloseAttempted(test.iterator) {
				t.Fatal("pending StreamJoin EOF Close attempt was hidden by wrapper")
			}
			if !tableIteratorHasRetryableNextError(test.iterator) {
				t.Fatal("pending StreamJoin EOF cleanup was not propagated as a retryable Next error")
			}
		})
	}

	// A pending cleanup diagnostic alone is not proof that Next already
	// attempted Close. In particular, ProjectDistinct must not turn that
	// diagnostic into a phantom one-shot Close boundary.
	joinWithoutAttempt := &streamJoinIterator{
		leftDone:        true,
		pendingChildErr: errors.New("probe cleanup pending without Close attempt"),
	}
	wrappedWithoutAttempt := &projectDistinctTableIterator{inner: joinWithoutAttempt}
	if hasTableIteratorCloseAttempted(wrappedWithoutAttempt) {
		t.Fatal("pending StreamJoin cleanup diagnostic was mistaken for a Next-owned Close attempt")
	}
	if !tableIteratorHasRetryableNextError(wrappedWithoutAttempt) {
		t.Fatal("pending StreamJoin cleanup diagnostic was not propagated as retryable")
	}
}

func TestStreamJoinRetriesPendingProbeCloseAfterCancellationRecovery(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	probeRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(13)})
	buildRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(13)})
	closeFailure := errors.New("probe close temporarily failed after cancellation")
	probeSource := &p8211CancelProbeIterator{
		row: probeRow, cancel: cancel, closeErr: closeFailure, pendingClose: true,
	}
	factoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return probeSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{buildRow})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	joinedIterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, got := joinedIterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation", ok, got)
	}
	retryCtx := NewEvaluationContext()
	if _, ok, got := joinedIterator.Next(retryCtx); got != nil || !ok {
		t.Fatalf("recovery Next=(ok=%t, err=%v), want joined row", ok, got)
	}
	if _, ok, got := joinedIterator.Next(retryCtx); ok || !errors.Is(got, closeFailure) {
		t.Fatalf("first EOF Next=(ok=%t, err=%v), want retryable Close failure", ok, got)
	}
	if probeSource.closeCalls != 1 || probeSource.nextCalls != 2 {
		t.Fatalf("first EOF attempt calls Next=%d Close=%d, want 2/1", probeSource.nextCalls, probeSource.closeCalls)
	}
	if _, ok, got := joinedIterator.Next(retryCtx); ok || got != nil {
		t.Fatalf("EOF retry=(ok=%t, err=%v), want clean EOF after Close retry", ok, got)
	}
	if probeSource.closeCalls != 2 || probeSource.nextCalls != 2 || factoryCalls != 1 {
		t.Fatalf("retry calls Next=%d Close=%d factory=%d, want 2/2/1",
			probeSource.nextCalls, probeSource.closeCalls, factoryCalls)
	}
	if _, ok, got := joinedIterator.Next(retryCtx); ok || got != nil {
		t.Fatalf("terminal EOF=(ok=%t, err=%v), want clean EOF", ok, got)
	}
	if probeSource.closeCalls != 2 || probeSource.nextCalls != 2 {
		t.Fatalf("terminal EOF repeated child work: Next=%d Close=%d, want 2/2",
			probeSource.nextCalls, probeSource.closeCalls)
	}
}


// A pending probe Close retry must not block the unmatched build-side tail.
// Full outer Join first publishes the retained unmatched probe row, reports
// the first EOF cleanup failure, then resumes at the same right-tail cursor
// after the next demand completes child cleanup.
func TestStreamFullOuterJoinResumesRightTailAfterPendingProbeCloseRetry(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	probeRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(13)})
	buildRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(99)})
	closeFailure := errors.New("probe close temporarily failed before full-outer tail")
	probeSource := &p8211CancelProbeIterator{
		row: probeRow, cancel: cancel, closeErr: closeFailure, pendingClose: true,
	}
	factoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return probeSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{buildRow})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindFullOuter)
	if err != nil {
		t.Fatal(err)
	}
	joinedIterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, got := joinedIterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation", ok, got)
	}
	retryCtx := NewEvaluationContext()
	leftOnly, ok, got := joinedIterator.Next(retryCtx)
	if got != nil || !ok {
		t.Fatalf("probe recovery=(ok=%t, err=%v), want unmatched probe row", ok, got)
	}
	if value, found, fieldErr := leftOnly.FieldWithContext("id", retryCtx); fieldErr != nil || !found || value.String() != "13" {
		t.Fatalf("left-only id=(%v, found=%t, err=%v), want 13", value, found, fieldErr)
	}
	if value, found, fieldErr := leftOnly.FieldWithContext("key", retryCtx); fieldErr != nil || !found || value.Kind() != KindNull {
		t.Fatalf("left-only key=(%v, found=%t, err=%v), want null", value, found, fieldErr)
	}

	if _, ok, got := joinedIterator.Next(retryCtx); ok || !errors.Is(got, closeFailure) {
		t.Fatalf("first EOF=(ok=%t, err=%v), want pending probe Close failure", ok, got)
	}
	if probeSource.closeCalls != 1 || probeSource.nextCalls != 2 {
		t.Fatalf("first EOF calls Next=%d Close=%d, want 2/1", probeSource.nextCalls, probeSource.closeCalls)
	}

	rightTail, ok, got := joinedIterator.Next(retryCtx)
	if got != nil || !ok {
		t.Fatalf("right-tail retry=(ok=%t, err=%v), want unmatched build row", ok, got)
	}
	if value, found, fieldErr := rightTail.FieldWithContext("key", retryCtx); fieldErr != nil || !found || value.String() != "99" {
		t.Fatalf("right-tail key=(%v, found=%t, err=%v), want 99", value, found, fieldErr)
	}
	if value, found, fieldErr := rightTail.FieldWithContext("id", retryCtx); fieldErr != nil || !found || value.Kind() != KindNull {
		t.Fatalf("right-tail id=(%v, found=%t, err=%v), want null", value, found, fieldErr)
	}
	if probeSource.closeCalls != 2 || probeSource.nextCalls != 2 || factoryCalls != 1 {
		t.Fatalf("right-tail resume calls Next=%d Close=%d factory=%d, want 2/2/1",
			probeSource.nextCalls, probeSource.closeCalls, factoryCalls)
	}
	if _, ok, got := joinedIterator.Next(retryCtx); ok || got != nil {
		t.Fatalf("terminal EOF=(ok=%t, err=%v), want clean EOF", ok, got)
	}
	if probeSource.closeCalls != 2 || probeSource.nextCalls != 2 {
		t.Fatalf("terminal EOF repeated child work: Next=%d Close=%d, want 2/2",
			probeSource.nextCalls, probeSource.closeCalls)
	}
}


// P10-3501: the final right-tail row is committed before retained snapshot
// refunds run. A failed refund must not replay that row, and Close must keep
// retrying the remaining reservation independently.
func TestStreamJoinRetriesFinalRightTailRefundWithoutRepublishingRow(t *testing.T) {
	reservationOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	snapshotReservation := newRetainedByteReservation(reservationOwner)
	if err := snapshotReservation.Reserve(16); err != nil {
		t.Fatalf("reserve build snapshot: %v", err)
	}
	matchReservation := newRetainedByteReservation(reservationOwner)
	if err := matchReservation.Reserve(16); err != nil {
		t.Fatalf("reserve match tracking: %v", err)
	}
	// Leave accounting for only one of the two refunds. The final-tail cleanup
	// must release the first reservation and retain the second for retry.
	if !reservationOwner.releaseBytes(16) {
		t.Fatal("failed to inject one outstanding reservation refund")
	}

	buildRow := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(21)},
		RecordField{Name: "payload", Value: TextValue("right-only")},
	)
	iterator := &streamJoinIterator{
		kind: JoinKindRightOuter,
		initialized: true,
		leftDone: true,
		leftColumns: []TableColumn{{Name: "id"}},
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows: []Value{buildRow},
		},
		trackRight: true,
		rightMatched: []bool{false},
		materializedRightReservation: snapshotReservation,
		matchTrackingReservation: matchReservation,
	}
	outputCtx := NewEvaluationContext()
	row, ok, err := iterator.Next(outputCtx)
	if err != nil || !ok {
		t.Fatalf("final tail Next=(ok=%t, err=%v), want one unmatched row", ok, err)
	}
	if value, found, fieldErr := row.FieldWithContext("key", outputCtx); fieldErr != nil || !found || value.String() != "21" {
		t.Fatalf("published tail key=(%v, found=%t, err=%v), want 21", value, found, fieldErr)
	}
	if iterator.rightTailIndex != 1 || iterator.rightRows != nil {
		t.Fatalf("final tail commit index=%d rightRows=%p, want committed index 1 and released snapshot", iterator.rightTailIndex, iterator.rightRows)
	}
	if iterator.materializedRightReservation != nil || iterator.matchTrackingReservation != matchReservation {
		t.Fatal("tail cleanup did not independently release snapshot and retain failed match reservation")
	}
	if snapshotReservation.Bytes() != 0 || matchReservation.Bytes() != 16 {
		t.Fatalf("reservation bytes snapshot=%d match=%d, want 0/16", snapshotReservation.Bytes(), matchReservation.Bytes())
	}

	// The next demand surfaces the retained cleanup failure. It must not
	// reconstruct or republish the already committed final tail row.
	if repeated, repeatedOK, repeatedErr := iterator.Next(outputCtx); repeatedOK || repeatedErr == nil {
		t.Fatalf("post-tail Next=(%v, ok=%t, err=%v), want cleanup error without row", repeated, repeatedOK, repeatedErr)
	}
	if iterator.rightTailIndex != 1 || iterator.matchTrackingReservation != matchReservation {
		t.Fatalf("cleanup failure changed committed tail state: index=%d matchReservation=%p",
			iterator.rightTailIndex, iterator.matchTrackingReservation)
	}
	// The right-outer tail output contains the null left column plus the
	// two build columns. Join reserves 24 bytes of record overhead and 24
	// bytes per output field before publishing the public row.
	if outputCtx.BytesConsumed() != 96 {
		t.Fatalf("published output budget=%d, want caller-owned 96 bytes for 3 fields", outputCtx.BytesConsumed())
	}

	// Repair the deliberately inconsistent owner accounting and retry Close.
	if err := reservationOwner.consumeBytes(16); err != nil {
		t.Fatalf("repair match reservation accounting: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful independent refund retry", err)
	}
	if iterator.matchTrackingReservation != nil || matchReservation.Bytes() != 0 || reservationOwner.BytesConsumed() != 0 {
		t.Fatal("successful Close retry left match-tracking reservation charged")
	}
	if iterator.rightTailIndex != 1 {
		t.Fatalf("Close retry rewound final tail index to %d, want 1", iterator.rightTailIndex)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
}


type p3710PendingOutputEOFIterator struct {
	pending    bool
	nextCalls  int
	closeCalls int
}

func (it *p3710PendingOutputEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	switch it.nextCalls {
	case 1:
		// The source cursor reached EOF, but still has one committed tail row.
		return Value{}, false, nil
	case 2:
		it.pending = false
		return TextValue("tail"), true, nil
	default:
		return Value{}, false, nil
	}
}
func (it *p3710PendingOutputEOFIterator) Close() error {
	it.closeCalls++
	return nil
}
func (it *p3710PendingOutputEOFIterator) tableIteratorCleanupPending() bool {
	return it.pending
}
func (it *p3710PendingOutputEOFIterator) tableIteratorHasPendingOutput() bool {
	return it.pending
}

func TestValidatingIteratorPreservesOwnerWithPendingOutputAtEOF(t *testing.T) {
	child := &p3710PendingOutputEOFIterator{pending: true}
	iterator := &validatingTableIterator{inner: child}
	err := iterator.finish(nil)
	var cleanupOnlyErr joinCleanupOnlyError
	if !errors.As(err, &cleanupOnlyErr) {
		t.Fatalf("finish EOF error=%v, want cleanup-only pending-tail diagnostic", err)
	}
	if iterator.closed || child.closeCalls != 0 {
		t.Fatalf("validator closed=%t child Close calls=%d, want open/0", iterator.closed, child.closeCalls)
	}
}

func TestValidatingIteratorNextPreservesPendingOutputAcrossEOF(t *testing.T) {
	child := &p3710PendingOutputEOFIterator{pending: true}
	iterator := &validatingTableIterator{inner: child}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil {
		t.Fatalf("first Next = (ok=%t, err=%v), want cleanup-only EOF boundary", ok, err)
	}
	var cleanupOnlyErr joinCleanupOnlyError
	if !errors.As(err, &cleanupOnlyErr) {
		t.Fatalf("first Next error=%v, want cleanup-only EOF boundary", err)
	}
	if iterator.closed || child.closeCalls != 0 {
		t.Fatalf("after EOF validator closed=%t child Close calls=%d, want open/0", iterator.closed, child.closeCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second Next = (ok=%t, err=%v), want pending tail row", ok, err)
	}
	if value, isText := row.Text(); !isText || value != "tail" {
		t.Fatalf("second Next row=%v, want text tail", row)
	}
	if child.closeCalls != 0 {
		t.Fatalf("child Close calls after tail publication=%d, want 0", child.closeCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("terminal Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if !iterator.closed || child.closeCalls != 1 {
		t.Fatalf("after terminal EOF validator closed=%t child Close calls=%d, want closed/1", iterator.closed, child.closeCalls)
	}
}
