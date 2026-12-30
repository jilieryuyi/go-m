package runtime

import (
	"errors"
	"testing"
)

func TestStreamJoinInitializationRollsBackIndexBudgetBeforeSameContextRetry(t *testing.T) {
	rightKeyCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			rightKeyCalls++
			if rightKeyCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return NumberFromInt64(7), nil
		})},
	})
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows: []Value{
			mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
			rightRow,
		},
	}
	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	leftSource := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left:      leftSource,
		right:     right,
		leftKeys:  []string{"id"},
		rightKeys: []string{"key"},
		kind:      JoinKindInner,
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v); want transient build-key budget error", ok, err)
	}
	if iterator.initialized {
		t.Fatal("Join published a partially built index")
	}
	// Materialize retains one schema estimate and two row slots (112 bytes).
	// The failed build must refund the hash header, first key/bucket entries,
	// and all other unpublished index reservations.
	if got := ctx.BytesConsumed(); got != 112 {
		t.Fatalf("bytes consumed after failed initialization = %d; want retained snapshot 112", got)
	}

	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("same-context retry = (ok=%v, err=%v); want joined row", ok, err)
	}
	value, found := row.Field("id")
	if !found || value.String() != "7" {
		t.Fatalf("joined id = %v, found=%v; want 7", value, found)
	}
	if rightKeyCalls != 2 {
		t.Fatalf("right key evaluations = %d; want 2", rightKeyCalls)
	}
	if leftSource.nextCalls != 1 {
		t.Fatalf("left source pulls = %d; want 1", leftSource.nextCalls)
	}
	_ = iterator.Close()
}

func TestStreamJoinFallbackEntryAndGrowthReservationRollsBackAtomically(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(7))}))
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(7))}))
	joined, err := left.JoinLazy(right, []string{"key"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	// Materialization retains one schema estimate and one row slot (88 bytes)
	// and the hash-index header reserves 64. A 159-byte limit leaves only
	// seven bytes for the first slot.
	limited := NewEvaluationContextWithLimits(nil, 100, 159)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next = (ok=%v, err=%v); want fallback-index budget error", ok, err)
	}
	if iterator.(*validatingTableIterator).inner.(*streamJoinIterator).initialized {
		t.Fatal("Join published an index after fallback reservation failed")
	}
	if got := limited.BytesConsumed(); got != 88 {
		t.Fatalf("bytes after failed fallback reservation = %d; want materialized snapshot 88", got)
	}

	// The failed attempt must not retain a partial fallback entry. A fresh
	// context can rebuild from the retained materialized snapshot.
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v); want joined row", ok, err)
	}
	value, found := row.Field("key")
	items, isList := value.List()
	if !found || !isList || len(items) != 1 || items[0].String() != "7" {
		t.Fatalf("joined key = %v, found=%v; want original one-item composite key", value, found)
	}
}

func TestStreamJoinCloseReleasesPublishedIndexReservationFromOwningContext(t *testing.T) {
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(8)}))
	estimate, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindFullOuter)
	if err != nil {
		t.Fatal(err)
	}
	iterator := &streamJoinIterator{
		left: &sliceTableIterator{}, right: right,
		leftKeys: []string{"id"}, rightKeys: []string{"key"}, kind: JoinKindFullOuter,
	}
	owner := NewEvaluationContext()
	if err := iterator.initialize(owner); err != nil {
		t.Fatal(err)
	}
	if iterator.indexReservation == nil || iterator.indexReservation.Context() != owner ||
		iterator.matchTrackingReservation == nil || iterator.matchTrackingReservation.Context() != owner {
		t.Fatal("index and match-tracking reservations must both belong to the owning context")
	}
	if got := iterator.indexReservation.Bytes() + iterator.matchTrackingReservation.Bytes(); got != estimate.BudgetBytes() {
		t.Fatalf("index+match-tracking reservation = %d, want budget %d", got, estimate.BudgetBytes())
	}
	// Join owns both the detached build snapshot and its published index.
	// The snapshot and index reservations must both be returned on Close.
	if got := owner.BytesConsumed(); got < estimate.BudgetBytes() {
		t.Fatalf("total charged bytes = %d; smaller than index estimate %d", got, estimate.BudgetBytes())
	}
	snapshotBytes := owner.BytesConsumed() - estimate.BudgetBytes()
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close = %d; want snapshot and index reservations released (snapshot was %d)", got, snapshotBytes)
	}
	if iterator.indexReservation != nil || iterator.matchTrackingReservation != nil {
		t.Fatal("Close retained index or match-tracking reservation ownership")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated Close = %d; want zero after idempotent release", got)
	}
}

type joinCloseErrorIterator struct {
	closeErr   error
	closeCalls int
}

func (it *joinCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}
func (it *joinCloseErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *joinCloseErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinCloseReleasesOwnedResourcesWhenProbeCloseFails(t *testing.T) {
	closeErr := errors.New("probe iterator close failed")
	owner := NewEvaluationContext()
	if err := owner.consumeBytes(32); err != nil {
		t.Fatal(err)
	}
	indexReservation := newRetainedByteReservation(owner)
	if err := indexReservation.Reserve(64); err != nil {
		t.Fatal(err)
	}
	left := &joinCloseErrorIterator{closeErr: closeErr}
	rightSnapshot := &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
	}}
	iterator := &streamJoinIterator{
		left:              left,
		rightRows:         rightSnapshot,
		materializedRight: rightSnapshot,
		buckets:           map[string][]int{"7": {0}},
		fallbackRows:      []int{0},
		rightMatched:      []bool{false},
		candidates:        []int{0},
		currentLeft:       mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
		indexReservation:  indexReservation,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, closeErr) {
		t.Fatalf("first Close() error = %v; want probe close error", firstErr)
	}
	if got := owner.BytesConsumed(); got != 32 {
		t.Fatalf("bytes after failed probe Close = %d; want unrelated 32-byte charge retained", got)
	}
	if iterator.rightRows != nil || iterator.materializedRight != nil ||
		iterator.buckets != nil || iterator.fallbackRows != nil ||
		iterator.rightMatched != nil || iterator.candidates != nil ||
		iterator.currentLeft.IsValid() {
		t.Fatal("Close retained Join build/probe references after probe close error")
	}
	secondErr := iterator.Close()
	if !errors.Is(secondErr, closeErr) {
		t.Fatalf("second Close() error = %v; want original probe close error", secondErr)
	}
	if left.closeCalls != 1 {
		t.Fatalf("probe Close calls = %d; want exactly one", left.closeCalls)
	}
	if got := owner.BytesConsumed(); got != 32 {
		t.Fatalf("bytes after repeated Close = %d; want unchanged 32-byte unrelated charge", got)
	}
}

func TestStreamJoinDropsBuildSourceGraphAfterMaterialization(t *testing.T) {
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator := &streamJoinIterator{
		left:      &sliceTableIterator{},
		right:     right,
		leftKeys:  []string{"id"},
		rightKeys: []string{"key"},
		kind:      JoinKindInner,
	}
	ctx := NewEvaluationContext()
	if err := iterator.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if iterator.right != nil {
		t.Fatal("Join retained the original build source after materialization")
	}
	if iterator.materializedRight == nil {
		t.Fatal("Join did not retain the materialized build snapshot")
	}
	if iterator.materializedRight.planSources != nil {
		t.Fatal("materialized snapshot retained its source plan graph")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after Close = %d, want zero", got)
	}
}
