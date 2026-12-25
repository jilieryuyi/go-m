package runtime

import (
	"context"
	"errors"
	"testing"
)

// RightOuter emits unmatched build rows in source order. A matched row between
// two unmatched rows must be skipped without disturbing the resumable tail
// cursor when construction of the following row is canceled.
func TestStreamRightOuterTailLazyPayloadCancellationAfterMatchedRows(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(1)},
		RecordField{Name: "payload", Value: TextValue("first")},
	)
	matched := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(2)},
		RecordField{Name: "payload", Value: TextValue("matched")},
	)
	payloadCalls := 0
	last := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(3), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 {
				cancel()
			}
			return TextValue("last"), nil
		})},
	})

	iterator := &streamJoinIterator{
		left: &countingJoinIterator{},
		kind: JoinKindRightOuter,
		leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows: []Value{first, matched, last},
		},
		trackRight: true,
		rightMatched: []bool{false, true, false},
		leftDone: true,
	}

	firstRow, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first tail row = (ok=%t, err=%v), want first unmatched row", ok, err)
	}
	firstPayload, found, err := firstRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || firstPayload.String() != `"first"` {
		t.Fatalf("first payload = (%v, found=%t, err=%v), want first", firstPayload, found, err)
	}
	if iterator.rightTailIndex != 1 {
		t.Fatalf("tail cursor after first emission = %d, want 1", iterator.rightTailIndex)
	}

	// The tail row is published as a lazy record. Its payload callback must
	// not run during Next; cancellation belongs to the later lazy field read.
	lastRow, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("last tail row = (ok=%t, err=%v), want lazy final unmatched row", ok, err)
	}
	if iterator.rightTailIndex != 3 || iterator.hasPendingOutput || payloadCalls != 0 {
		t.Fatalf("after lazy publication: tailIndex=%d pending=%t payloadCalls=%d, want 3/false/0",
			iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls)
	}

	if _, found, err := lastRow.FieldWithContext("payload", NewEvaluationContextWithContext(host)); !found || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled payload read = (found=%t, err=%v), want cancellation", found, err)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload calls after cancellation = %d, want 1", payloadCalls)
	}
	retryPayload, found, err := lastRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || retryPayload.String() != `"last"` {
		t.Fatalf("healthy payload retry = (%v, found=%t, err=%v), want last", retryPayload, found, err)
	}
	if iterator.rightTailIndex != 3 || iterator.hasPendingOutput || payloadCalls != 2 {
		t.Fatalf("after payload retry: tailIndex=%d pending=%t payloadCalls=%d, want 3/false/2",
			iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// A budget rejection after skipping matched build rows must leave the tail
// cursor at the first unmatched row. A later context with sufficient budget
// must emit that row exactly once.
func TestStreamRightOuterTailBudgetRetryAfterMatchedRows(t *testing.T) {
	first := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(1)},
		RecordField{Name: "payload", Value: TextValue("first")},
	)
	matched := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(2)},
		RecordField{Name: "payload", Value: TextValue("matched")},
	)
	last := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(3)},
		RecordField{Name: "payload", Value: TextValue("unmatched")},
	)
	iterator := &streamJoinIterator{
		left: &countingJoinIterator{},
		kind: JoinKindRightOuter,
		leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows: []Value{first, matched, last},
		},
		trackRight: true,
		rightMatched: []bool{false, true, false},
		leftDone: true,
	}

	firstRow, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first tail row = (ok=%t, err=%v), want first unmatched row", ok, err)
	}
	firstPayload, found, err := firstRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || firstPayload.String() != `"first"` {
		t.Fatalf("first payload = (%v, found=%t, err=%v), want first", firstPayload, found, err)
	}
	if iterator.rightTailIndex != 1 {
		t.Fatalf("tail cursor after first emission = %d, want 1", iterator.rightTailIndex)
	}

	// The next attempt skips the matched build row, then fails to reserve the
	// following unmatched output. The committed skip must survive that retry.
	rejected := NewEvaluationContextWithLimits(nil, 1, 1)
	if _, ok, err := iterator.Next(rejected); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("budget-limited Next = (ok=%t, err=%v), want byte-limit rejection", ok, err)
	}
	if iterator.rightTailIndex != 2 || iterator.hasPendingOutput {
		t.Fatalf("after budget rejection: tailIndex=%d pending=%t, want 2/false",
			iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if got := rejected.BytesConsumed(); got != 0 {
		t.Fatalf("rejected context retained %d bytes, want 0", got)
	}

	retry := NewEvaluationContextWithLimits(nil, 4096, 4096)
	row, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want final unmatched tail row", ok, err)
	}
	payload, found, err := row.FieldWithContext("payload", retry)
	if err != nil || !found || payload.String() != `"unmatched"` {
		t.Fatalf("payload = (%v, found=%t, err=%v), want unmatched", payload, found, err)
	}
	if iterator.rightTailIndex != 3 || iterator.hasPendingOutput {
		t.Fatalf("after retry: tailIndex=%d pending=%t, want 3/false",
			iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}


func TestStreamRightOuterTailFinalCommitReleasesBuildReservations(t *testing.T) {
	snapshotOwner := NewEvaluationContext()
	matchOwner := NewEvaluationContext()
	snapshotReservation := newRetainedByteReservation(snapshotOwner)
	matchReservation := newRetainedByteReservation(matchOwner)
	if err := snapshotReservation.Reserve(17); err != nil {
		t.Fatalf("reserve build snapshot: %v", err)
	}
	if err := matchReservation.Reserve(9); err != nil {
		t.Fatalf("reserve match tracking: %v", err)
	}

	iterator := &streamJoinIterator{
		kind: JoinKindRightOuter,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}},
			rows:   []Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})},
		},
		materializedRight:            &Table{rows: []Value{mustRecord(t)}},
		materializedRightReservation: snapshotReservation,
		rightMatched:                 []bool{false},
		matchTrackingReservation:     matchReservation,
	}
	iterator.commitRightTailRow(0)

	if iterator.rightTailIndex != 1 {
		t.Fatalf("tail cursor = %d, want 1", iterator.rightTailIndex)
	}
	if iterator.rightRows != nil || iterator.materializedRight != nil || iterator.rightMatched != nil {
		t.Fatalf("final tail commit retained build state: rightRows=%p materializedRight=%p rightMatched=%v",
			iterator.rightRows, iterator.materializedRight, iterator.rightMatched)
	}
	if iterator.materializedRightReservation != nil || iterator.matchTrackingReservation != nil {
		t.Fatal("final tail commit retained build reservation owners")
	}
	if got := snapshotOwner.BytesConsumed(); got != 0 {
		t.Fatalf("snapshot owner retained %d bytes, want 0", got)
	}
	if got := matchOwner.BytesConsumed(); got != 0 {
		t.Fatalf("match owner retained %d bytes, want 0", got)
	}
	if iterator.resourceCleanupErr != nil {
		t.Fatalf("final tail commit cleanup error = %v", iterator.resourceCleanupErr)
	}
}


func TestStreamRightOuterTailFinalCommitRetriesReservationRefund(t *testing.T) {
	snapshotOwner := NewEvaluationContext()
	matchOwner := NewEvaluationContext()
	snapshotReservation := newRetainedByteReservation(snapshotOwner)
	matchReservation := newRetainedByteReservation(matchOwner)
	if err := snapshotReservation.Reserve(17); err != nil {
		t.Fatalf("reserve build snapshot: %v", err)
	}
	if err := matchReservation.Reserve(9); err != nil {
		t.Fatalf("reserve match tracking: %v", err)
	}
	// Damage only the snapshot owner's ledger. The tail commit must preserve
	// that reservation owner while independently refunding match tracking.
	if !snapshotOwner.releaseBytes(17) {
		t.Fatal("failed to inject snapshot refund inconsistency")
	}

	iterator := &streamJoinIterator{
		kind: JoinKindRightOuter,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}},
			rows:   []Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})},
		},
		materializedRight:            &Table{rows: []Value{mustRecord(t)}},
		materializedRightReservation: snapshotReservation,
		rightMatched:                 []bool{false},
		matchTrackingReservation:     matchReservation,
	}
	iterator.commitRightTailRow(0)

	if iterator.resourceCleanupErr == nil {
		t.Fatal("final tail commit succeeded despite damaged snapshot refund ledger")
	}
	if iterator.materializedRightReservation != snapshotReservation ||
		snapshotReservation.Bytes() != 17 {
		t.Fatal("failed snapshot refund lost its reservation owner")
	}
	if iterator.matchTrackingReservation != nil || matchReservation.Bytes() != 0 {
		t.Fatal("successful match-tracking refund retained its reservation owner")
	}
	if iterator.rightRows != nil || iterator.materializedRight != nil || iterator.rightMatched != nil {
		t.Fatal("failed refund retained build snapshot or match data")
	}

	// Repair the original owner and retry through the normal Close lifecycle.
	if err := snapshotOwner.consumeBytes(17); err != nil {
		t.Fatalf("repair snapshot owner ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry: %v", err)
	}
	if iterator.materializedRightReservation != nil || snapshotReservation.Bytes() != 0 {
		t.Fatal("Close retry retained the snapshot reservation")
	}
	if got := snapshotOwner.BytesConsumed(); got != 0 {
		t.Fatalf("snapshot owner retained %d bytes after retry, want 0", got)
	}
	if got := matchOwner.BytesConsumed(); got != 0 {
		t.Fatalf("match owner retained %d bytes after retry, want 0", got)
	}
	if iterator.resourceCleanupErr != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful Close retry retained cleanup state")
	}
}


func TestStreamRightOuterTailFinalCommitRetriesAllReservationRefunds(t *testing.T) {
	snapshotOwner := NewEvaluationContext()
	matchOwner := NewEvaluationContext()
	indexOwner := NewEvaluationContext()
	cacheOwner := NewEvaluationContext()
	snapshotReservation := newRetainedByteReservation(snapshotOwner)
	matchReservation := newRetainedByteReservation(matchOwner)
	indexReservation := newRetainedByteReservation(indexOwner)
	cacheReservation := newRetainedByteReservation(cacheOwner)

	reservations := []struct {
		name  string
		owner *EvaluationContext
		value *retainedByteReservation
		bytes int64
	}{
		{name: "snapshot", owner: snapshotOwner, value: snapshotReservation, bytes: 17},
		{name: "match tracking", owner: matchOwner, value: matchReservation, bytes: 9},
		{name: "probe index", owner: indexOwner, value: indexReservation, bytes: 13},
		{name: "probe key cache", owner: cacheOwner, value: cacheReservation, bytes: 5},
	}
	for _, reservation := range reservations {
		if err := reservation.value.Reserve(reservation.bytes); err != nil {
			t.Fatalf("reserve %s: %v", reservation.name, err)
		}
		if !reservation.owner.releaseBytes(reservation.bytes) {
			t.Fatalf("inject %s refund inconsistency", reservation.name)
		}
	}

	iterator := &streamJoinIterator{
		kind: JoinKindRightOuter,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}},
			rows:   []Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})},
		},
		materializedRight:                 &Table{rows: []Value{mustRecord(t)}},
		materializedRightReservation:      snapshotReservation,
		rightMatched:                      []bool{false},
		matchTrackingReservation:          matchReservation,
		indexReservation:                  indexReservation,
		fallbackLeftKeyValues:             []Value{NumberFromInt64(1)},
		fallbackLeftKeyValueReady:         []bool{true},
		fallbackLeftKeyValuesReservation:  cacheReservation,
	}
	iterator.commitRightTailRow(0)

	if iterator.resourceCleanupErr == nil {
		t.Fatal("final tail commit succeeded despite four damaged refund ledgers")
	}
	for _, reservation := range reservations {
		if reservation.value.Bytes() != reservation.bytes {
			t.Errorf("%s reservation bytes = %d, want %d", reservation.name, reservation.value.Bytes(), reservation.bytes)
		}
	}
	if iterator.materializedRightReservation != snapshotReservation ||
		iterator.matchTrackingReservation != matchReservation ||
		iterator.indexReservation != indexReservation ||
		iterator.fallbackLeftKeyValuesReservation != cacheReservation {
		t.Fatal("final tail commit lost at least one failed reservation owner")
	}
	if iterator.rightRows != nil || iterator.materializedRight != nil || iterator.rightMatched != nil {
		t.Fatal("final tail commit retained build data after refund failures")
	}
	if iterator.fallbackLeftKeyValues != nil || iterator.fallbackLeftKeyValueReady != nil {
		t.Fatal("final tail commit retained probe key cache data after refund failure")
	}

	// Restore every original ledger, then require one Close retry to finish all
	// four independent refunds without losing or double-refunding an owner.
	for _, reservation := range reservations {
		if err := reservation.owner.consumeBytes(reservation.bytes); err != nil {
			t.Fatalf("repair %s owner ledger: %v", reservation.name, err)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry: %v", err)
	}
	for _, reservation := range reservations {
		if reservation.value.Bytes() != 0 {
			t.Errorf("%s reservation retained %d bytes after retry", reservation.name, reservation.value.Bytes())
		}
		if got := reservation.owner.BytesConsumed(); got != 0 {
			t.Errorf("%s owner retained %d bytes after retry", reservation.name, got)
		}
	}
	if iterator.materializedRightReservation != nil ||
		iterator.matchTrackingReservation != nil ||
		iterator.indexReservation != nil ||
		iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("Close retry retained a reservation owner")
	}
	if iterator.resourceCleanupErr != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful Close retry retained cleanup state")
	}
}


func TestStreamRightOuterTailCloseRetriesOnlyRemainingReservationRefunds(t *testing.T) {
	snapshotOwner := NewEvaluationContext()
	matchOwner := NewEvaluationContext()
	indexOwner := NewEvaluationContext()
	cacheOwner := NewEvaluationContext()
	snapshotReservation := newRetainedByteReservation(snapshotOwner)
	matchReservation := newRetainedByteReservation(matchOwner)
	indexReservation := newRetainedByteReservation(indexOwner)
	cacheReservation := newRetainedByteReservation(cacheOwner)

	reservations := []struct {
		name  string
		owner *EvaluationContext
		value *retainedByteReservation
		bytes int64
	}{
		{name: "snapshot", owner: snapshotOwner, value: snapshotReservation, bytes: 17},
		{name: "match tracking", owner: matchOwner, value: matchReservation, bytes: 9},
		{name: "probe index", owner: indexOwner, value: indexReservation, bytes: 13},
		{name: "probe key cache", owner: cacheOwner, value: cacheReservation, bytes: 5},
	}
	for _, reservation := range reservations {
		if err := reservation.value.Reserve(reservation.bytes); err != nil {
			t.Fatalf("reserve %s: %v", reservation.name, err)
		}
		if !reservation.owner.releaseBytes(reservation.bytes) {
			t.Fatalf("inject %s refund inconsistency", reservation.name)
		}
	}

	iterator := &streamJoinIterator{
		materializedRightReservation:     snapshotReservation,
		matchTrackingReservation:         matchReservation,
		indexReservation:                 indexReservation,
		fallbackLeftKeyValues:            []Value{NumberFromInt64(1)},
		fallbackLeftKeyValueReady:        []bool{true},
		fallbackLeftKeyValuesReservation: cacheReservation,
	}
	if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("initial Close error = %v, want retained-resource cleanup", err)
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("initial failed Close did not retain cleanup ownership")
	}

	// Repair only snapshot and match-tracking ledgers. The next Close must
	// release those owners once while preserving the two still-failing owners.
	for _, reservation := range reservations[:2] {
		if err := reservation.owner.consumeBytes(reservation.bytes); err != nil {
			t.Fatalf("repair %s owner ledger: %v", reservation.name, err)
		}
	}
	if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("partial Close retry error = %v, want remaining cleanup failure", err)
	}
	if iterator.materializedRightReservation != nil || iterator.matchTrackingReservation != nil {
		t.Fatal("partial retry retained owners whose refunds succeeded")
	}
	if iterator.indexReservation != indexReservation ||
		iterator.fallbackLeftKeyValuesReservation != cacheReservation {
		t.Fatal("partial retry lost an owner whose refund is still failing")
	}
	if snapshotReservation.Bytes() != 0 || matchReservation.Bytes() != 0 {
		t.Fatal("partial retry did not clear successful reservation bytes")
	}
	if indexReservation.Bytes() != 13 || cacheReservation.Bytes() != 5 {
		t.Fatal("partial retry changed bytes for still-failing reservations")
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("partial retry cleared pending cleanup while owners remain")
	}

	for _, reservation := range reservations[2:] {
		if err := reservation.owner.consumeBytes(reservation.bytes); err != nil {
			t.Fatalf("repair %s owner ledger: %v", reservation.name, err)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close retry: %v", err)
	}
	for _, reservation := range reservations {
		if reservation.value.Bytes() != 0 {
			t.Errorf("%s reservation retained %d bytes", reservation.name, reservation.value.Bytes())
		}
		if got := reservation.owner.BytesConsumed(); got != 0 {
			t.Errorf("%s owner retained %d bytes", reservation.name, got)
		}
	}
	if iterator.materializedRightReservation != nil ||
		iterator.matchTrackingReservation != nil ||
		iterator.indexReservation != nil ||
		iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("final retry retained a reservation owner")
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("final retry left cleanup pending")
	}
}


func TestStreamJoinCloseRetryPreservesTerminalErrorAfterRefundRecovery(t *testing.T) {
	terminalErr := errors.New("join probe evaluation failed")
	owner := NewEvaluationContext()
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(23); err != nil {
		t.Fatalf("reserve build snapshot: %v", err)
	}
	// Force the first Close refund to fail without changing the reservation.
	if !owner.releaseBytes(23) {
		t.Fatal("failed to inject refund inconsistency")
	}
	iterator := &streamJoinIterator{
		terminalErr:                   terminalErr,
		materializedRightReservation: reservation,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, terminalErr) {
		t.Fatalf("first Close error = %v, want terminal cause", firstErr)
	}
	if !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close error = %v, want retained-resource cleanup cause", firstErr)
	}
	if reservation.Bytes() != 23 || iterator.materializedRightReservation != reservation {
		t.Fatal("failed first refund lost the retained reservation")
	}

	if err := owner.consumeBytes(23); err != nil {
		t.Fatalf("repair owner ledger: %v", err)
	}
	retryErr := iterator.Close()
	if !errors.Is(retryErr, terminalErr) {
		t.Fatalf("recovered Close error = %v, want original terminal cause", retryErr)
	}
	if errors.Is(retryErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("recovered Close retained transient cleanup cause: %v", retryErr)
	}
	if iterator.materializedRightReservation != nil || reservation.Bytes() != 0 {
		t.Fatal("recovered Close retained the refunded reservation")
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("recovered Close reports pending cleanup")
	}

	replayedErr := iterator.Close()
	if replayedErr != retryErr {
		t.Fatalf("repeated Close error identity = %p, want stable retry result %p", replayedErr, retryErr)
	}
	if !errors.Is(replayedErr, terminalErr) {
		t.Fatalf("repeated Close error = %v, lost original terminal cause", replayedErr)
	}
}


// The unmatched RightOuter tail uses the same retained output reservation as
// probe-side matches. A failed cross-context transfer must leave the tail row
// and its original reservation owner untouched until a healthy retry emits it.
func TestStreamRightOuterTailOutputReservationTransferRetry(t *testing.T) {
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(41), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("tail-transfer"), nil
		})},
	})
	source := &countingJoinIterator{}
	iterator := &streamJoinIterator{
		left:        source,
		kind:        JoinKindRightOuter,
		leftColumns: []TableColumn{{Name: "left_id"}},
		initialized: true,
		leftDone:    true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows:    []Value{rightRow},
		},
		trackRight:   true,
		rightMatched: []bool{false},
	}

	const outputFields = 3 // null-extended left_id plus key and payload
	const outputBytes int64 = 24 + outputFields*24
	originalOwner := NewEvaluationContextWithLimits(nil, 100, outputBytes)
	if err := iterator.reserveOutput(originalOwner, outputFields); err != nil {
		t.Fatalf("initial output reservation: %v", err)
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, outputBytes-1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized tail retry = (ok=%v, err=%v), want byte-limit error", ok, err)
	}
	if got := originalOwner.BytesConsumed(); got != outputBytes {
		t.Fatalf("original owner after failed transfer = %d, want %d", got, outputBytes)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized owner retained %d bytes, want 0", got)
	}
	if iterator.rightTailIndex != 0 || iterator.hasPendingOutput {
		t.Fatalf("failed transfer advanced tail: index=%d pending=%t, want 0/false",
			iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if payloadCalls != 0 || source.nextCalls != 0 {
		t.Fatalf("failed transfer work: payload=%d probe reads=%d, want 0/0", payloadCalls, source.nextCalls)
	}

	finalOwner := NewEvaluationContextWithLimits(nil, 100, outputBytes)
	row, ok, err := iterator.Next(finalOwner)
	if err != nil || !ok {
		t.Fatalf("healthy tail retry = (ok=%v, err=%v), want unmatched row", ok, err)
	}
	if got := originalOwner.BytesConsumed(); got != 0 {
		t.Fatalf("original owner retained %d bytes after transfer, want 0", got)
	}
	if got := finalOwner.BytesConsumed(); got != outputBytes {
		t.Fatalf("final owner charge = %d, want %d", got, outputBytes)
	}
	if iterator.rightTailIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("published tail state: index=%d pending=%t, want 1/false",
			iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if payloadCalls != 0 || source.nextCalls != 0 {
		t.Fatalf("publication forced lazy payload or probed source: payload=%d reads=%d, want 0/0",
			payloadCalls, source.nextCalls)
	}
	payload, found, err := row.FieldWithContext("payload", finalOwner)
	if err != nil || !found {
		t.Fatalf("tail payload = (found=%t, err=%v), want lazy field", found, err)
	}
	if value, _ := payload.Text(); value != "tail-transfer" {
		t.Fatalf("tail payload = %q, want tail-transfer", value)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload evaluations = %d, want 1 after explicit demand", payloadCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := finalOwner.BytesConsumed(); got != outputBytes {
		t.Fatalf("Close refunded emitted output charge: got %d, want %d", got, outputBytes)
	}
}
