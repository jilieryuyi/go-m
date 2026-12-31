package runtime

import (
	"errors"
	"testing"
)

func TestStreamJoinCloseReleasesBuildSnapshotAndIndexReservations(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("Next = (ok=%v, err=%v); want one joined row before exhaustion", ok, err)
	}
	if got := ctx.BytesConsumed(); got <= 72 {
		t.Fatalf("bytes before Close = %d; want build snapshot/index reservations plus 72-byte emitted row", got)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 72 {
		t.Fatalf("bytes after Close = %d; want only the escaped 72-byte output row", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 72 {
		t.Fatalf("bytes after repeated Close = %d; want escaped output charge to remain 72", got)
	}
}

func TestStreamJoinPermanentBuildKeyFailureReleasesSnapshotReservation(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	buildFailure := errors.New("build key evaluation failed")
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return Value{}, buildFailure
		})},
	})
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows:    []Value{rightRow},
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, got := iterator.Next(ctx); ok || !errors.Is(got, buildFailure) {
		t.Fatalf("Next = (ok=%v, err=%v); want permanent build-key error", ok, got)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after terminal build failure = %d; want snapshot/index reservations released", got)
	}
	if err := iterator.Close(); !errors.Is(err, buildFailure) {
		t.Fatalf("Close after terminal failure = %v; want cached terminal build failure", err)
	}
	if err := iterator.Close(); !errors.Is(err, buildFailure) {
		t.Fatalf("repeated Close after terminal failure = %v; want stable cached terminal build failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated cleanup = %d; want 0", got)
	}
}

func TestStreamJoinCloseErrorStillReleasesAllRetainedBuildState(t *testing.T) {
	closeFailure := errors.New("join probe source close failed")
	left, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return &lifecycleGroupIterator{closeErr: closeFailure}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	joinIterator := streamJoinIteratorForTest(t, iterator)

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	// Probe EOF closes the exhausted source immediately. Its completed Close
	// diagnostic is surfaced by Next, while Join still releases every retained
	// build/index reservation during the same EOF cleanup path.
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, closeFailure) {
		t.Fatalf("Next = (ok=%v, err=%v), want EOF with the probe-source close diagnostic", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after EOF cleanup = %d, want all build/index reservations released", got)
	}
	if !joinIterator.closed || joinIterator.left != nil {
		t.Fatalf("Join terminal state: closed=%t left=%v, want closed with detached probe", joinIterator.closed, joinIterator.left)
	}
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, closeFailure) {
		t.Fatalf("closed Next = (ok=%t, err=%v), want stable probe Close diagnostic", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after closed Next = %d, want all build/index reservations released", got)
	}

	for attempt := 1; attempt <= 2; attempt++ {
		if err := iterator.Close(); !errors.Is(err, closeFailure) {
			t.Fatalf("Close attempt %d = %v, want original probe-source close error", attempt, err)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("bytes after Close attempt %d = %d, want all build/index reservations released", attempt, got)
		}
	}
}

func TestStreamJoinIndexReservationUsesOwnedToken(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	// This test exercises ownership of the hash-index token, so bypass the
	// cost-based chooser that may select nested-loop for this one-row fixture.
	joined, err := left.JoinLazyWithPhysicalPlan(right, []string{"id"}, []string{"key"}, JoinPhysicalPlan{
		Kind:               JoinKindInner,
		BuildSide:          JoinBuildSideRight,
		PreferredStrategy:  JoinStrategyHash,
		ExecutableStrategy: JoinStrategyHash,
		Executable:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	joinIterator := streamJoinIteratorForTest(t, iterator)
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, hasRow, err := iterator.Next(ctx); err != nil || !hasRow {
		t.Fatalf("Next = (hasRow=%v, err=%v), want one joined row", hasRow, err)
	}
	if joinIterator.indexReservation == nil || joinIterator.indexReservation.Bytes() == 0 {
		t.Fatal("Join did not retain its hash-index reservation token before Close")
	}
	if got := ctx.BytesConsumed(); got <= 72 {
		t.Fatalf("bytes before Close = %d, want index/snapshot reservation plus emitted output", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if joinIterator.indexReservation != nil {
		t.Fatal("Join retained its hash-index reservation token after Close")
	}
	if got := ctx.BytesConsumed(); got != 72 {
		t.Fatalf("bytes after Close = %d, want escaped output charge only", got)
	}
}

func TestJoinInsideDistinctKeepsIndependentReservationOwnersAcrossContexts(t *testing.T) {
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	join := &streamJoinIterator{
		left:        &sliceTableIterator{rows: leftRows},
		right:       right,
		leftKeys:    []string{"id"},
		rightKeys:   []string{"key"},
		kind:        JoinKindInner,
		leftColumns: []TableColumn{{Name: "id"}},
	}
	iterator := &distinctTableIterator{
		inner:    join,
		keyNames: []string{"id"},
	}
	first := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, ok, err := iterator.Next(first); err != nil || !ok {
		t.Fatalf("first composed Next=(ok=%v, err=%v), want first joined row", ok, err)
	}
	firstTotal := first.BytesConsumed()
	if firstTotal == 0 {
		t.Fatal("first context has no retained join/distinct charges")
	}
	// The first candidate has been emitted, but Join keeps the completed
	// probe row cached until the next call advances the left source. This is
	// an idle boundary, not pending candidate work that should migrate owners.
	if !join.haveLeft || join.nextCandidate() || join.hasPendingProbeWork() {
		t.Fatalf("Join probe checkpoint after first row: haveLeft=%t nextCandidate=%t leftKeyPending=%t pendingOutput=%t pendingEquality=%t outputReservation=%t publishedOutputReservation=%t returnedOutputReservation=%t, want cached completed row with no pending work",
			join.haveLeft, join.nextCandidate(), join.leftKeyPending, join.hasPendingOutput,
			join.pendingEquality != nil, join.outputReservation != nil,
			join.publishedOutputReservation != nil, join.returnedOutputReservation != nil)
	}
	joinOwned := int64(0)
	if join.materializedRightReservation != nil {
		joinOwned += join.materializedRightReservation.Bytes()
	}
	if join.indexReservation != nil {
		joinOwned += join.indexReservation.Bytes()
	}
	distinctOwned := iterator.resourceReservation.Bytes()
	if joinOwned <= 0 || distinctOwned <= 0 {
		t.Fatalf("reservation ownership not established: join=%d distinct=%d", joinOwned, distinctOwned)
	}
	const outputBytes int64 = 24 + 2*24
	if firstTotal != joinOwned+distinctOwned+outputBytes {
		t.Fatalf("first context bytes=%d, want join %d + distinct %d + emitted output %d", firstTotal, joinOwned, distinctOwned, outputBytes)
	}

	second := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	row, ok, err := iterator.Next(second)
	if err != nil || !ok {
		t.Fatalf("second composed Next=(ok=%v, err=%v), want second distinct row", ok, err)
	}
	value, found, err := row.FieldWithContext("id", second)
	if err != nil || !found || value.String() != "2" {
		t.Fatalf("second joined id=(%v, found=%v, err=%v), want 2", value, found, err)
	}
	// The first row has escaped to the caller. Its output charge remains
	// with the first context; only the Distinct index reservation transfers.
	if got := first.BytesConsumed(); got != joinOwned+outputBytes {
		materializedOwnerFirst := join.materializedRightReservation != nil && join.materializedRightReservation.Context() == first
		indexOwnerFirst := join.indexReservation != nil && join.indexReservation.Context() == first
		materializedBytes, indexBytes := int64(0), int64(0)
		if join.materializedRightReservation != nil { materializedBytes = join.materializedRightReservation.Bytes() }
		if join.indexReservation != nil { indexBytes = join.indexReservation.Bytes() }
		t.Fatalf("first context retained %d bytes, want join-owned %d + published output %d; Join owner state: materialized=%d (first=%t) index=%d (first=%t) secondContext=%d leftDone=%t closed=%t pendingWork=%t",
			got, joinOwned, outputBytes, materializedBytes, materializedOwnerFirst,
			indexBytes, indexOwnerFirst, second.BytesConsumed(), join.leftDone, join.closed, join.hasPendingProbeWork())
	}
	// The second row is a new distinct key, so its index entry is admitted
	// in addition to the transferred index balance. Compare against the
	// post-admission owner rather than the pre-Next snapshot.
	secondDistinctOwned := iterator.resourceReservation.Bytes()
	if secondDistinctOwned <= distinctOwned {
		t.Fatalf("Distinct index did not grow for the second unique key: before=%d after=%d", distinctOwned, secondDistinctOwned)
	}
	if got := second.BytesConsumed(); got != secondDistinctOwned+outputBytes {
		t.Fatalf("second context retained %d bytes, want updated Distinct index %d + emitted output %d", got, secondDistinctOwned, outputBytes)
	}

	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	// The two output records have escaped to the caller, so their logical
	// output charges remain. Only iterator-owned snapshot/index reservations
	// are refunded by Close.
	if got := first.BytesConsumed(); got != outputBytes {
		t.Fatalf("first context bytes after composed Close=%d, want emitted output charge %d", got, outputBytes)
	}
	if got := second.BytesConsumed(); got != outputBytes {
		t.Fatalf("second context bytes after composed Close=%d, want emitted output charge %d", got, outputBytes)
	}
}

func TestStreamJoinCloseAfterTransientIndexAdmissionFailureReleasesBuildSnapshot(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	// This regression targets hash-index admission, not the cost-based
	// strategy chooser. Force the hash implementation so a one-row fixture
	// cannot silently select nested-loop and bypass the index reservation.
	joined, err := left.JoinLazyWithPhysicalPlan(right, []string{"id"}, []string{"key"}, JoinPhysicalPlan{
		Kind: JoinKindInner,
		BuildSide: JoinBuildSideRight,
		PreferredStrategy: JoinStrategyHash,
		ExecutableStrategy: JoinStrategyHash,
		Executable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	// The build snapshot (88 bytes) fits, but the first 64-byte index
	// reservation does not. The transient failure must leave the iterator
	// retryable while retaining only the completed snapshot.
	ctx := NewEvaluationContextWithLimits(nil, 100, 100)
	if _, ok, got := iterator.Next(ctx); ok || !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("Next = (ok=%v, err=%v), want transient index-admission failure", ok, got)
	}
	if got := ctx.BytesConsumed(); got != 88 {
		t.Fatalf("bytes after failed index admission = %d, want retained 88-byte build snapshot", got)
	}

	// Closing instead of retrying must release the snapshot's original owner
	// and must not leave a partially built index reservation behind.
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close = %d, want all Join-owned reservations released", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated Close = %d, want 0", got)
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 4096)); err != nil || ok {
		t.Fatalf("Next after Close = (ok=%v, err=%v), want clean closed iterator", ok, err)
	}
}

func TestStreamJoinRightTailReleasesBuildAndMatchTrackingAfterLastRow(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(20)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightOuter)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	first, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("first Next=(ok=%v, err=%v), want first unmatched right row", ok, err)
	}
	if value, found, fieldErr := first.FieldWithContext("key", ctx); fieldErr != nil || !found || value.String() != "10" {
		t.Fatalf("first right-tail key=(%v, found=%v, err=%v), want 10", value, found, fieldErr)
	}
	if ctx.BytesConsumed() <= 72 {
		t.Fatalf("bytes after first right-tail row=%d, want snapshot and match tracking retained", ctx.BytesConsumed())
	}

	second, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("second Next=(ok=%v, err=%v), want second unmatched right row", ok, err)
	}
	if value, found, fieldErr := second.FieldWithContext("key", ctx); fieldErr != nil || !found || value.String() != "20" {
		t.Fatalf("second right-tail key=(%v, found=%v, err=%v), want 20", value, found, fieldErr)
	}
	// Each escaped two-column outer-join row retains its independent 72-byte output
	// charge. The last tail commit must eagerly release both the build snapshot
	// and right-match bitmap without requiring a subsequent EOF call.
	if got, want := ctx.BytesConsumed(), int64(144); got != want {
		t.Fatalf("bytes after final right-tail row=%d, want only two emitted output charges (%d)", got, want)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got, want := ctx.BytesConsumed(), int64(144); got != want {
		t.Fatalf("bytes after Close=%d, want escaped output charges %d", got, want)
	}
}

// P10-1972: RightOuter initialization admits match tracking before the hash
// index. If the later index admission fails, the local match-tracking token
// must be refunded while the completed build snapshot remains retryable.
func TestStreamJoinIndexAdmissionFailureRollsBackMatchTrackingReservation(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(10)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightOuter)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	// The one-row build snapshot is 88 bytes. A 100-byte budget admits the
	// snapshot and right-match bitmap, but not the subsequent 64-byte index.
	first := NewEvaluationContextWithLimits(nil, 100, 100)
	if _, ok, got := iterator.Next(first); ok || !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("first Next=(ok=%v, err=%v), want transient hash-index admission failure", ok, got)
	}
	if got := first.BytesConsumed(); got != 88 {
		t.Fatalf("first context retained %d bytes after rollback, want only 88-byte build snapshot", got)
	}

	// A fresh context can rebuild the local index from the retained snapshot.
	// The source is not reopened and the prior context is fully refunded.
	retry := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	row, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want unmatched right-tail row", ok, err)
	}
	if value, found, fieldErr := row.FieldWithContext("key", retry); fieldErr != nil || !found || value.String() != "10" {
		t.Fatalf("right-tail key=(%v, found=%v, err=%v), want 10", value, found, fieldErr)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("first context retained %d bytes after successful retry, want 0", got)
	}
	// The final right-tail commit releases the build snapshot, match bitmap,
	// and probe index before returning the last unmatched row. Only the
	// escaped two-column output record remains charged to the retry context.
	if got, want := retry.BytesConsumed(), int64(72); got != want {
		t.Fatalf("retry context retained %d bytes, want only emitted output charge %d", got, want)
	}
	validated, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("iterator type = %T, want *validatingTableIterator", iterator)
	}
	joinIterator, ok := validated.inner.(*streamJoinIterator)
	if !ok {
		t.Fatalf("validated inner iterator type = %T, want *streamJoinIterator", validated.inner)
	}
	if joinIterator.materializedRightReservation != nil || joinIterator.matchTrackingReservation != nil || joinIterator.indexReservation != nil {
		t.Fatal("final right-tail commit retained build/index reservation owners")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("first context bytes after Close=%d, want 0", got)
	}
}


func TestStreamJoinIndexAdmissionFailureRetriesAcrossMultipleContexts(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(10)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazyWithPhysicalPlan(right, []string{"id"}, []string{"key"}, JoinPhysicalPlan{
		Kind: JoinKindRightOuter,
		BuildSide: JoinBuildSideRight,
		PreferredStrategy: JoinStrategyHash,
		ExecutableStrategy: JoinStrategyHash,
		Executable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	first := NewEvaluationContextWithLimits(nil, 100, 100)
	if _, ok, got := iterator.Next(first); ok || !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("first Next=(ok=%v, err=%v), want transient hash-index admission failure", ok, got)
	}
	if got := first.BytesConsumed(); got != 88 {
		t.Fatalf("first context retained %d bytes, want only the 88-byte build snapshot", got)
	}

	// The second failed attempt must transfer the snapshot owner rather than
	// charge a second snapshot or leave ownership attached to the first context.
	second := NewEvaluationContextWithLimits(nil, 100, 100)
	if _, ok, got := iterator.Next(second); ok || !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("second Next=(ok=%v, err=%v), want another transient index-admission failure", ok, got)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("first context retained %d bytes after transfer, want 0", got)
	}
	if got := second.BytesConsumed(); got != 88 {
		t.Fatalf("second context retained %d bytes after rollback, want only the 88-byte build snapshot", got)
	}

	third := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	row, ok, err := iterator.Next(third)
	if err != nil || !ok {
		t.Fatalf("third Next=(ok=%v, err=%v), want unmatched right-tail row", ok, err)
	}
	if value, found, fieldErr := row.FieldWithContext("key", third); fieldErr != nil || !found || value.String() != "10" {
		t.Fatalf("right-tail key=(%v, found=%v, err=%v), want 10", value, found, fieldErr)
	}
	if got := second.BytesConsumed(); got != 0 {
		t.Fatalf("second context retained %d bytes after successful transfer, want 0", got)
	}
	if got, want := third.BytesConsumed(), int64(72); got != want {
		t.Fatalf("third context retained %d bytes, want only emitted output charge %d", got, want)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if first.BytesConsumed() != 0 || second.BytesConsumed() != 0 {
		t.Fatalf("old contexts retained bytes after Close: first=%d second=%d", first.BytesConsumed(), second.BytesConsumed())
	}
	if got := third.BytesConsumed(); got != 72 {
		t.Fatalf("third context bytes after Close=%d, want escaped output charge 72", got)
	}
}


func TestStreamJoinReservationTransferAcrossOwnersIsAtomic(t *testing.T) {
	firstOwner := NewEvaluationContextWithLimits(nil, 100, 256)
	secondOwner := NewEvaluationContextWithLimits(nil, 100, 256)
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 95)
	first := newRetainedByteReservation(firstOwner)
	second := newRetainedByteReservation(secondOwner)
	if err := first.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if err := second.Reserve(32); err != nil {
		t.Fatal(err)
	}
	join := &streamJoinIterator{
		materializedRightReservation: first,
		indexReservation: second,
	}

	if err := join.transferRetainedReservations(tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Join transfer to undersized destination error=%v, want ErrEvaluationByteLimit", err)
	}
	if first.Context() != firstOwner || second.Context() != secondOwner {
		t.Fatal("failed Join transfer changed a reservation owner")
	}
	if firstOwner.BytesConsumed() != 64 || secondOwner.BytesConsumed() != 32 || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("balances after failed Join transfer: first=%d second=%d destination=%d, want 64/32/0",
			firstOwner.BytesConsumed(), secondOwner.BytesConsumed(), tooSmall.BytesConsumed())
	}

	destination := NewEvaluationContextWithLimits(nil, 100, 128)
	if err := join.transferRetainedReservations(destination); err != nil {
		t.Fatalf("retry Join transfer: %v", err)
	}
	if first.Context() != destination || second.Context() != destination {
		t.Fatal("successful Join transfer did not update every reservation owner")
	}
	if firstOwner.BytesConsumed() != 0 || secondOwner.BytesConsumed() != 0 || destination.BytesConsumed() != 96 {
		t.Fatalf("balances after successful Join transfer: first=%d second=%d destination=%d, want 0/0/96",
			firstOwner.BytesConsumed(), secondOwner.BytesConsumed(), destination.BytesConsumed())
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
	if destination.BytesConsumed() != 0 {
		t.Fatalf("destination retained %d bytes after Join releases, want 0", destination.BytesConsumed())
	}
}
