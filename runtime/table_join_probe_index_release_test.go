package runtime

import "testing"

type joinProbeEOFOnlyIterator struct {
	nextCalls int
	closeCalls int
}

func (it *joinProbeEOFOnlyIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *joinProbeEOFOnlyIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *joinProbeEOFOnlyIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinReleasesLookupIndexAtProbeEOFButRetainsTailBitmap(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 4096, 4096)
	indexReservation := newRetainedByteReservation(ctx)
	if err := indexReservation.Reserve(100); err != nil {
		t.Fatal(err)
	}
	matchReservation := newRetainedByteReservation(ctx)
	if err := matchReservation.Reserve(24); err != nil {
		t.Fatal(err)
	}
	source := &joinProbeEOFOnlyIterator{}
	iterator := &streamJoinIterator{
		left: source,
		kind: JoinKindRightAnti,
		initialized: true,
		rightRows: &Table{columns: []TableColumn{{Name: "key"}}},
		trackRight: true,
		rightMatched: []bool{false},
		buckets: map[string][]int{"key": {0}},
		fallbackRows: []int{0},
		candidates: []int{0},
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		indexReservation: indexReservation,
		matchTrackingReservation: matchReservation,
	}

	if got := ctx.BytesConsumed(); got != 124 {
		t.Fatalf("initial retained bytes=%d, want 124", got)
	}
	ok, err := iterator.loadLeft(ctx)
	if err != nil || ok {
		t.Fatalf("loadLeft at EOF = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if !iterator.leftDone || iterator.left != nil {
		t.Fatalf("probe state: leftDone=%t left=%v, want true/nil", iterator.leftDone, iterator.left)
	}
	if iterator.buckets != nil || iterator.fallbackRows != nil || iterator.candidates != nil {
		t.Fatalf("lookup structures remain after probe EOF: buckets=%v fallback=%v candidates=%v",
			iterator.buckets, iterator.fallbackRows, iterator.candidates)
	}
	if len(iterator.leftKeys) != 0 || len(iterator.rightKeys) != 0 {
		t.Fatalf("key plans remain after probe EOF: left=%v right=%v", iterator.leftKeys, iterator.rightKeys)
	}
	if len(iterator.rightMatched) != 1 || iterator.rightMatched[0] {
		t.Fatalf("right match bitmap=%v, want retained [false]", iterator.rightMatched)
	}
	if iterator.indexReservation != nil {
		t.Fatal("lookup-index reservation remains after probe EOF")
	}
	if iterator.matchTrackingReservation == nil {
		t.Fatal("right-tail match reservation was released too early")
	}
	if got := ctx.BytesConsumed(); got != 24 {
		t.Fatalf("bytes after probe EOF=%d, want only 24-byte tail bitmap", got)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("probe calls Next=%d Close=%d, want 1/1", source.nextCalls, source.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after final Close=%d, want 0", got)
	}
}
