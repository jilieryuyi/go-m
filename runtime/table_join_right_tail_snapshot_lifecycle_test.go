package runtime

import (
	"errors"
	"strings"
	"testing"
)

// P10-991: a real lazy right-tail join keeps the build snapshot owned by the
// context that materialized it, while each emitted tail row detaches its own
// output charge from the iterator. Consuming the final tail slot must release
// the snapshot even before the caller asks for EOF.
func TestStreamJoinRightTailReleasesSnapshotAfterFinalRowAcrossContexts(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}, {Name: "tag"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "tag", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "tag", Value: TextValue("second")}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightOuter)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok { t.Fatalf("first tail Next=(ok=%t, err=%v), want first row", ok, err) }
	if tag, found := first.Field("tag"); !found {
		t.Fatal("first tail row missing tag")
	} else if got, _ := tag.Text(); got != "first" { t.Fatalf("first tail tag=%q", got) }
	firstCharge := firstContext.BytesConsumed()
	if firstCharge <= 0 { t.Fatal("first context should own snapshot and detached first output") }

	inner := iterator.(*validatingTableIterator).inner.(*streamJoinIterator)
	if inner.materializedRightReservation == nil || inner.materializedRightReservation.Bytes() == 0 {
		t.Fatal("build snapshot reservation was released before final tail row")
	}
	snapshotBytes := inner.materializedRightReservation.Bytes()

	secondContext := NewEvaluationContext()
	second, ok, err := iterator.Next(secondContext)
	if err != nil || !ok { t.Fatalf("second tail Next=(ok=%t, err=%v), want second row", ok, err) }
	if tag, found := second.Field("tag"); !found {
		t.Fatal("second tail row missing tag")
	} else if got, _ := tag.Text(); got != "second" { t.Fatalf("second tail tag=%q", got) }

	if inner.materializedRightReservation != nil || inner.rightRows != nil || inner.materializedRight != nil {
		t.Fatal("final tail commit retained build snapshot state")
	}
	if got := firstContext.BytesConsumed(); got >= firstCharge {
		t.Fatalf("first context bytes after final tail=%d, before=%d; snapshot charge %d was not released", got, firstCharge, snapshotBytes)
	}
	if got := secondContext.BytesConsumed(); got <= 0 {
		t.Fatal("second context should retain its detached output charge")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want clean EOF", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if firstContext.BytesConsumed() <= 0 || secondContext.BytesConsumed() <= 0 {
		t.Fatal("Close must not refund detached output rows owned by callers")
	}
}


// P10-2333: releasing the right-tail match bitmap happens when the final
// unmatched row is committed, not on the following EOF call. A failed refund
// must not retract the row already transferred to the caller, and the next
// lifecycle call must retry the retained bitmap owner without emitting twice.
func TestStreamJoinRetriesMatchTrackingRefundAfterFinalRightTailCommit(t *testing.T) {
	matchOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	matchReservation := newRetainedByteReservation(matchOwner)
	if err := matchReservation.Reserve(16); err != nil {
		t.Fatalf("reserve match bitmap: %v", err)
	}
	right := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(7)},
		RecordField{Name: "payload", Value: TextValue("tail")},
	)
	iterator := &streamJoinIterator{
		kind: JoinKindRightOuter,
		initialized: true,
		leftDone: true,
		leftColumns: []TableColumn{{Name: "id"}},
		rightRows: &Table{columns: []TableColumn{{Name: "key"}, {Name: "payload"}}, rows: []Value{right}},
		trackRight: true,
		rightMatched: []bool{false},
		matchTrackingReservation: matchReservation,
	}
	// Simulate an inconsistent ledger before the final-tail commit attempts
	// to refund the match bitmap. The reservation must remain owned on failure.
	if !matchOwner.releaseBytes(16) {
		t.Fatal("failed to inject match bitmap refund accounting inconsistency")
	}
	outputOwner := NewEvaluationContext()
	row, ok, err := iterator.Next(outputOwner)
	if err != nil || !ok {
		t.Fatalf("final tail Next=(ok=%t, err=%v), want committed row", ok, err)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || payload.String() != `"tail"` {
		t.Fatalf("returned payload=(%v, found=%t, err=%v), want tail", payload, found, err)
	}
	if iterator.rightTailIndex != 1 || iterator.rightRows != nil || iterator.hasPendingOutput {
		t.Fatalf("final commit state: tail=%d rows=%p pending=%t, want 1/nil/false",
			iterator.rightTailIndex, iterator.rightRows, iterator.hasPendingOutput)
	}

	// The commit path has attempted the refund; restore the accounting only
	// after confirming that ownership remains attached to the iterator.
	if iterator.matchTrackingReservation != matchReservation || iterator.resourceCleanupErr == nil ||
		!strings.Contains(iterator.resourceCleanupErr.Error(), "join match tracking tail release") ||
		matchReservation.Bytes() != 16 {
		t.Fatalf("failed tail refund state: owner=%p bytes=%d cleanupErr=%v",
			iterator.matchTrackingReservation, matchReservation.Bytes(), iterator.resourceCleanupErr)
	}
	if got := outputOwner.BytesConsumed(); got == 0 {
		t.Fatal("committed output row should retain its independent caller-owned charge")
	}

	if err := matchOwner.consumeBytes(16); err != nil {
		t.Fatalf("repair match bitmap accounting: %v", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err == nil {
		t.Fatalf("post-commit cleanup Next=(ok=%t, err=%v), want cleanup diagnostic and no duplicate row", ok, err)
	}
	if iterator.matchTrackingReservation != nil || matchReservation.Bytes() != 0 || matchOwner.BytesConsumed() != 0 {
		t.Fatalf("retry did not release match bitmap: owner=%p reservationBytes=%d contextBytes=%d",
			iterator.matchTrackingReservation, matchReservation.Bytes(), matchOwner.BytesConsumed())
	}
	if got := outputOwner.BytesConsumed(); got == 0 {
		t.Fatal("cleanup retry incorrectly refunded the output row already transferred to caller")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
}


// P10-2451 exercises independent reservation ownership when the final right
// tail row commits but both retained build owners fail their first refund.
func TestStreamJoinRetriesIndependentFinalTailReservationsInStages(t *testing.T) {
	buildOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	matchOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	buildReservation := newRetainedByteReservation(buildOwner)
	matchReservation := newRetainedByteReservation(matchOwner)
	if err := buildReservation.Reserve(32); err != nil {
		t.Fatalf("reserve build snapshot: %v", err)
	}
	if err := matchReservation.Reserve(16); err != nil {
		t.Fatalf("reserve match tracking: %v", err)
	}
	if !buildOwner.releaseBytes(32) || !matchOwner.releaseBytes(16) {
		t.Fatal("failed to inject independent final-tail refund faults")
	}
	row := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(7)},
		RecordField{Name: "payload", Value: TextValue("tail")},
	)
	iterator := &streamJoinIterator{
		kind: JoinKindRightOuter,
		initialized: true,
		leftDone: true,
		leftColumns: []TableColumn{{Name: "id"}},
		rightRows: &Table{columns: []TableColumn{{Name: "key"}, {Name: "payload"}}, rows: []Value{row}},
		trackRight: true,
		rightMatched: []bool{false},
		materializedRightReservation: buildReservation,
		matchTrackingReservation: matchReservation,
	}

	outputOwner := NewEvaluationContext()
	result, ok, nextErr := iterator.Next(outputOwner)
	if nextErr != nil || !ok {
		t.Fatalf("final tail Next=(ok=%t, err=%v), want committed tail row", ok, nextErr)
	}
	payload, found := result.Field("payload")
	if !found || payload.String() != `"tail"` {
		t.Fatalf("final tail payload=%v found=%t, want tail", payload, found)
	}
	if iterator.rightRows != nil || iterator.rightTailIndex != 1 ||
		iterator.materializedRightReservation != buildReservation ||
		iterator.matchTrackingReservation != matchReservation {
		t.Fatal("final tail commit lost independently failed reservation owners")
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("committed tail output did not retain caller-owned budget")
	}

	if err := buildOwner.consumeBytes(32); err != nil {
		t.Fatalf("repair build snapshot ledger: %v", err)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr == nil {
		t.Fatalf("cleanup Next=(ok=%t, err=%v), want remaining match-tracking cleanup diagnostic", ok, nextErr)
	}
	if iterator.materializedRightReservation != nil || buildOwner.BytesConsumed() != 0 {
		t.Fatal("staged retry did not release recovered build snapshot owner")
	}
	if iterator.matchTrackingReservation != matchReservation || matchReservation.Bytes() != 16 {
		t.Fatal("staged retry lost still-failing match-tracking owner")
	}

	if err := matchOwner.consumeBytes(16); err != nil {
		t.Fatalf("repair match tracking ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close retry=%v, want all final-tail owners released", err)
	}
	if iterator.matchTrackingReservation != nil || matchOwner.BytesConsumed() != 0 ||
		matchReservation.Bytes() != 0 || iterator.tableIteratorCleanupPending() {
		t.Fatal("final retry retained match-tracking cleanup ownership")
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("reservation cleanup incorrectly refunded output already transferred to caller")
	}
}


// The final right-tail commit releases three independently owned structures:
// the materialized build snapshot, the match bitmap, and the probe lookup
// index. A failure in each refund must retain only that owner for a later
// Close retry, without retracting the already-published row.
func TestStreamJoinRetriesAllFinalTailReservationRefundsIndependently(t *testing.T) {
	buildOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	matchOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	indexOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	buildReservation := newRetainedByteReservation(buildOwner)
	matchReservation := newRetainedByteReservation(matchOwner)
	indexReservation := newRetainedByteReservation(indexOwner)
	for _, item := range []struct {
		name string
		reservation *retainedByteReservation
		bytes int64
	}{
		{name: "build", reservation: buildReservation, bytes: 32},
		{name: "match", reservation: matchReservation, bytes: 16},
		{name: "index", reservation: indexReservation, bytes: 48},
	} {
		if err := item.reservation.Reserve(item.bytes); err != nil {
			t.Fatalf("reserve %s: %v", item.name, err)
		}
	}
	if !buildOwner.releaseBytes(32) || !matchOwner.releaseBytes(16) || !indexOwner.releaseBytes(48) {
		t.Fatal("failed to inject independent final-tail refund faults")
	}

	rightRow := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(9)},
		RecordField{Name: "payload", Value: TextValue("published")},
	)
	iterator := &streamJoinIterator{
		kind: JoinKindRightOuter,
		initialized: true,
		leftDone: true,
		leftColumns: []TableColumn{{Name: "id"}},
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows: []Value{rightRow},
		},
		materializedRightReservation: buildReservation,
		matchTrackingReservation: matchReservation,
		indexReservation: indexReservation,
		trackRight: true,
		rightMatched: []bool{false},
	}
	outputOwner := NewEvaluationContext()
	row, ok, err := iterator.Next(outputOwner)
	if err != nil || !ok {
		t.Fatalf("final tail Next=(ok=%t, err=%v), want published row", ok, err)
	}
	payload, found, fieldErr := row.FieldWithContext("payload", NewEvaluationContext())
	if fieldErr != nil || !found || payload.String() != `"published"` {
		t.Fatalf("published payload=(%v, found=%t, err=%v)", payload, found, fieldErr)
	}
	if iterator.rightRows != nil || iterator.rightTailIndex != 1 {
		t.Fatalf("final tail state rows=%p index=%d, want nil/1", iterator.rightRows, iterator.rightTailIndex)
	}
	if iterator.materializedRightReservation != buildReservation ||
		iterator.matchTrackingReservation != matchReservation ||
		iterator.indexReservation != indexReservation {
		t.Fatal("failed final-tail refunds lost one or more reservation owners")
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("published row did not retain its caller-owned output charge")
	}

	if err := buildOwner.consumeBytes(32); err != nil {
		t.Fatalf("repair build ledger: %v", err)
	}
	if err := iterator.Close(); err == nil {
		t.Fatal("first Close succeeded while match and index refunds remain broken")
	}
	if iterator.materializedRightReservation != nil || buildOwner.BytesConsumed() != 0 {
		t.Fatal("first Close retry did not release the recovered build owner")
	}
	if iterator.matchTrackingReservation != matchReservation || iterator.indexReservation != indexReservation {
		t.Fatal("first Close retry lost still-failing match or index owner")
	}

	if err := matchOwner.consumeBytes(16); err != nil {
		t.Fatalf("repair match ledger: %v", err)
	}
	if err := iterator.Close(); err == nil {
		t.Fatal("second Close succeeded while index refund remains broken")
	}
	if iterator.matchTrackingReservation != nil || matchOwner.BytesConsumed() != 0 {
		t.Fatal("second Close retry did not release recovered match owner")
	}
	if iterator.indexReservation != indexReservation || indexReservation.Bytes() != 48 {
		t.Fatal("second Close retry lost still-failing index owner")
	}

	if err := indexOwner.consumeBytes(48); err != nil {
		t.Fatalf("repair index ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close retry=%v, want success", err)
	}
	if iterator.indexReservation != nil || indexOwner.BytesConsumed() != 0 ||
		iterator.tableIteratorCleanupPending() {
		t.Fatal("final Close retry retained index cleanup ownership")
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("reservation retries refunded output already transferred to caller")
	}
}


func TestStreamJoinTransfersIndependentReservationOwnersAtomicallyAndRetries(t *testing.T) {
	buildOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	indexOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	matchOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	buildReservation := newRetainedByteReservation(buildOwner)
	indexReservation := newRetainedByteReservation(indexOwner)
	matchReservation := newRetainedByteReservation(matchOwner)
	for _, item := range []struct {
		name string
		reservation *retainedByteReservation
		bytes int64
	}{
		{name: "build", reservation: buildReservation, bytes: 32},
		{name: "index", reservation: indexReservation, bytes: 48},
		{name: "match", reservation: matchReservation, bytes: 16},
	} {
		if err := item.reservation.Reserve(item.bytes); err != nil {
			t.Fatalf("reserve %s: %v", item.name, err)
		}
	}

	iterator := &streamJoinIterator{
		materializedRightReservation: buildReservation,
		indexReservation: indexReservation,
		matchTrackingReservation: matchReservation,
	}
	firstDestination := NewEvaluationContextWithLimits(nil, 1024, 40)
	if err := iterator.transferRetainedReservations(firstDestination); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first transfer = %v, want destination byte-limit error", err)
	}
	// The multi-token transfer is all-or-nothing: a destination that
	// cannot admit the complete 96-byte set must not receive even the first
	// build token.
	if buildOwner.BytesConsumed() != 32 || firstDestination.BytesConsumed() != 0 {
		t.Fatalf("rejected atomic handoff source=%d destination=%d, want 32/0",
			buildOwner.BytesConsumed(), firstDestination.BytesConsumed())
	}
	if indexOwner.BytesConsumed() != 48 || matchOwner.BytesConsumed() != 16 {
		t.Fatalf("failed transfer changed untouched owners: index=%d match=%d, want 48/16",
			indexOwner.BytesConsumed(), matchOwner.BytesConsumed())
	}

	secondDestination := NewEvaluationContextWithLimits(nil, 1024, 96)
	if err := iterator.transferRetainedReservations(secondDestination); err != nil {
		t.Fatalf("retry independent-owner transfer: %v", err)
	}
	if firstDestination.BytesConsumed() != 0 || buildOwner.BytesConsumed() != 0 ||
		indexOwner.BytesConsumed() != 0 || matchOwner.BytesConsumed() != 0 ||
		secondDestination.BytesConsumed() != 96 {
		t.Fatalf("retry owner balances first=%d build=%d index=%d match=%d destination=%d, want 0/0/0/0/96",
			firstDestination.BytesConsumed(), buildOwner.BytesConsumed(), indexOwner.BytesConsumed(),
			matchOwner.BytesConsumed(), secondDestination.BytesConsumed())
	}
	for _, reservation := range []*retainedByteReservation{buildReservation, indexReservation, matchReservation} {
		if err := reservation.Release(); err != nil {
			t.Fatalf("release transferred reservation: %v", err)
		}
	}
	if secondDestination.BytesConsumed() != 0 {
		t.Fatalf("destination retained %d bytes after releasing all tokens, want 0", secondDestination.BytesConsumed())
	}
}
