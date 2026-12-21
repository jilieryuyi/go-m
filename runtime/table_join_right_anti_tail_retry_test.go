package runtime

import (
	"context"
	"errors"
	"testing"
)

// RightAnti uses the same right-side cursor as RightSemi, but emits only
// build rows that were never matched. A canceled probe EOF must be durable,
// and already-matched rows must be skipped exactly once on retry.
func TestStreamRightAntiRetriesTailAfterCanceledProbeEOF(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	rightRows := []Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "tag", Value: TextValue("matched")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(2)},
			RecordField{Name: "tag", Value: TextValue("anti-1")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(3)},
			RecordField{Name: "tag", Value: TextValue("anti-2")},
		),
	}
	source := &cancelAtEOFJoinIterator{cancel: cancel}
	iterator := &streamJoinIterator{
		left:        source,
		kind:        JoinKindRightAnti,
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "tag"}},
			rows:    rightRows,
		},
		trackRight:   true,
		rightMatched: []bool{true, false, false},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation after probe EOF", ok, err)
	}
	if !iterator.leftDone || iterator.rightTailIndex != 0 {
		t.Fatalf("canceled EOF checkpoint: leftDone=%t tailIndex=%d, want true/0",
			iterator.leftDone, iterator.rightTailIndex)
	}
	if source.index != 0 {
		t.Fatalf("probe source index = %d, want 0 for empty source", source.index)
	}

	for i, want := range []string{"anti-1", "anti-2"} {
		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil || !ok {
			t.Fatalf("tail row %d = (ok=%t, err=%v), want unmatched right row", i, ok, err)
		}
		tag, found, fieldErr := row.FieldWithContext("tag", NewEvaluationContext())
		if tagText, ok := tag.Text(); fieldErr != nil || !found || !ok || tagText != want {
			t.Fatalf("tail row %d tag = (%v, found=%t, err=%v), want %q",
				i, tag, found, fieldErr, want)
		}
		if iterator.rightTailIndex != i+2 {
			t.Fatalf("tail cursor after row %d = %d, want %d", i, iterator.rightTailIndex, i+2)
		}
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}


// P10-2334: RightAnti returns the retained build row directly rather than
// constructing a null-extended record. Its detached output charge must survive
// a failed final match-bitmap refund and the subsequent cleanup retry.
func TestStreamRightAntiRetriesFinalMatchBitmapRefundWithoutReemitting(t *testing.T) {
	matchOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	matchReservation := newRetainedByteReservation(matchOwner)
	if err := matchReservation.Reserve(16); err != nil {
		t.Fatalf("reserve match bitmap: %v", err)
	}
	if !matchOwner.releaseBytes(16) {
		t.Fatal("failed to inject match bitmap refund accounting inconsistency")
	}
	rightRow := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(11)},
		RecordField{Name: "tag", Value: TextValue("anti-tail")},
	)
	iterator := &streamJoinIterator{
		kind: JoinKindRightAnti,
		initialized: true,
		leftDone: true,
		rightRows: &Table{columns: []TableColumn{{Name: "key"}, {Name: "tag"}}, rows: []Value{rightRow}},
		trackRight: true,
		rightMatched: []bool{false},
		matchTrackingReservation: matchReservation,
	}
	outputOwner := NewEvaluationContext()
	row, ok, err := iterator.Next(outputOwner)
	if err != nil || !ok {
		t.Fatalf("RightAnti final tail Next=(ok=%t, err=%v), want emitted row", ok, err)
	}
	tag, found, err := row.FieldWithContext("tag", NewEvaluationContext())
	if err != nil || !found || tag.String() != `"anti-tail"` {
		t.Fatalf("emitted tag=(%v, found=%t, err=%v), want anti-tail", tag, found, err)
	}
	if iterator.rightTailIndex != 1 || iterator.rightRows != nil {
		t.Fatalf("final tail state: index=%d rows=%p, want 1/nil", iterator.rightTailIndex, iterator.rightRows)
	}
	if iterator.matchTrackingReservation != matchReservation || iterator.resourceCleanupErr == nil ||
		matchReservation.Bytes() != 16 {
		t.Fatalf("failed refund ownership: owner=%p bytes=%d cleanupErr=%v",
			iterator.matchTrackingReservation, matchReservation.Bytes(), iterator.resourceCleanupErr)
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("RightAnti output charge was not detached to caller")
	}

	if err := matchOwner.consumeBytes(16); err != nil {
		t.Fatalf("repair match bitmap accounting: %v", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err == nil {
		t.Fatalf("cleanup retry Next=(ok=%t, err=%v), want cleanup diagnostic and no duplicate row", ok, err)
	}
	if iterator.matchTrackingReservation != nil || matchReservation.Bytes() != 0 || matchOwner.BytesConsumed() != 0 {
		t.Fatalf("retry left match bitmap charged: owner=%p reservationBytes=%d contextBytes=%d",
			iterator.matchTrackingReservation, matchReservation.Bytes(), matchOwner.BytesConsumed())
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("cleanup retry refunded the RightAnti row already transferred to caller")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
}

// P10-2335: Explicit Close must retry a failed RightAnti final-tail bitmap
// refund without reclaiming the row charge already transferred to the caller.
func TestStreamRightAntiCloseRetriesFinalMatchBitmapRefund(t *testing.T) {
	matchOwner := NewEvaluationContextWithLimits(nil, 1024, 1024)
	matchReservation := newRetainedByteReservation(matchOwner)
	if err := matchReservation.Reserve(16); err != nil {
		t.Fatalf("reserve match bitmap: %v", err)
	}
	if !matchOwner.releaseBytes(16) {
		t.Fatal("failed to inject match bitmap refund accounting inconsistency")
	}
	rightRow := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(12)},
		RecordField{Name: "tag", Value: TextValue("anti-close")},
	)
	iterator := &streamJoinIterator{
		kind: JoinKindRightAnti,
		initialized: true,
		leftDone: true,
		rightRows: &Table{columns: []TableColumn{{Name: "key"}, {Name: "tag"}}, rows: []Value{rightRow}},
		trackRight: true,
		rightMatched: []bool{false},
		matchTrackingReservation: matchReservation,
	}
	outputOwner := NewEvaluationContext()
	row, ok, err := iterator.Next(outputOwner)
	if err != nil || !ok {
		t.Fatalf("RightAnti final tail Next=(ok=%t, err=%v), want emitted row", ok, err)
	}
	tag, found, err := row.FieldWithContext("tag", NewEvaluationContext())
	if err != nil || !found || tag.String() != `"anti-close"` {
		t.Fatalf("emitted tag=(%v, found=%t, err=%v), want anti-close", tag, found, err)
	}
	if iterator.rightTailIndex != 1 || iterator.rightRows != nil {
		t.Fatalf("final tail state: index=%d rows=%p, want 1/nil", iterator.rightTailIndex, iterator.rightRows)
	}
	if iterator.matchTrackingReservation != matchReservation || matchReservation.Bytes() != 16 {
		t.Fatalf("failed refund ownership: owner=%p bytes=%d",
			iterator.matchTrackingReservation, matchReservation.Bytes())
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("RightAnti output charge was not detached to caller")
	}

	if err := iterator.Close(); err == nil {
		t.Fatal("Close succeeded with an unrepaired match bitmap refund")
	}
	if iterator.matchTrackingReservation != matchReservation || matchReservation.Bytes() != 16 {
		t.Fatalf("failed Close discarded bitmap ownership: owner=%p bytes=%d",
			iterator.matchTrackingReservation, matchReservation.Bytes())
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("failed Close reclaimed the RightAnti row charge already transferred to caller")
	}

	if err := matchOwner.consumeBytes(16); err != nil {
		t.Fatalf("repair match bitmap accounting: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry after ledger repair: %v", err)
	}
	if iterator.matchTrackingReservation != nil || matchReservation.Bytes() != 0 ||
		matchOwner.BytesConsumed() != 0 {
		t.Fatalf("Close retry left match bitmap charged: owner=%p reservationBytes=%d contextBytes=%d",
			iterator.matchTrackingReservation, matchReservation.Bytes(), matchOwner.BytesConsumed())
	}
	if outputOwner.BytesConsumed() == 0 {
		t.Fatal("Close retry refunded the RightAnti row already transferred to caller")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated terminal Close: %v", err)
	}
}
