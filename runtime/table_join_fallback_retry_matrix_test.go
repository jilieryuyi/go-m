package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestJoinSemanticFallbackResumesAtCanceledSecondCandidate(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	produced := 0
	secondKey := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index > 0 {
				return Value{}, false, nil
			}
			produced++
			cancel()
			return NumberFromInt64(7), true, nil
		},
	}}
	rightRows := []Value{
		mustRecord(t,
			RecordField{Name: "key2", Value: ListValue(NumberFromInt64(8))},
			RecordField{Name: "tag", Value: TextValue("miss")},
		),
		mustRecord(t,
			RecordField{Name: "key2", Value: secondKey},
			RecordField{Name: "tag", Value: TextValue("hit")},
		),
	}
	right, err := TableFromRecords(rightRows)
	if err != nil {
		t.Fatal(err)
	}
	leftRow := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(7))})
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left:         source,
		right:        right,
		leftKeys:     []string{"key"},
		rightKeys:    []string{"key2"},
		kind:         JoinKindInner,
		leftColumns:  []TableColumn{{Name: "key"}},
		initialized:  true,
		rightRows:    right,
		fallbackRows: []int{0, 1},
		hashable:     true,
	}

	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation on second candidate", ok, got)
	}
	if iterator.candidateIndex != 1 || !iterator.haveLeft || iterator.matched {
		t.Fatalf("checkpoint: candidate=%d haveLeft=%t matched=%t, want 1/true/false",
			iterator.candidateIndex, iterator.haveLeft, iterator.matched)
	}
	if iterator.pendingEquality == nil || !iterator.pendingEqualityActive || iterator.pendingEqualityCandidate != 1 {
		t.Fatalf("composite equality checkpoint was not retained: state=%t active=%t candidate=%d",
			iterator.pendingEquality != nil, iterator.pendingEqualityActive, iterator.pendingEqualityCandidate)
	}
	if produced != 1 || source.nextCalls != 1 {
		t.Fatalf("before retry: generator calls=%d source reads=%d, want 1/1", produced, source.nextCalls)
	}

	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want second candidate match", ok, got)
	}
	tag, found, fieldErr := row.FieldWithContext("tag", NewEvaluationContext())
	if tagText, ok := tag.Text(); fieldErr != nil || !found || !ok || tagText != "hit" {
		t.Fatalf("tag = (%v, found=%t, err=%v), want hit", tag, found, fieldErr)
	}
	if iterator.candidateIndex != 2 || produced != 2 || source.nextCalls != 1 {
		t.Fatalf("after retry: candidate=%d generator calls=%d source reads=%d, want 2/2/1",
			iterator.candidateIndex, produced, source.nextCalls)
	}
	if iterator.pendingEquality != nil || iterator.pendingEqualityActive {
		t.Fatal("completed candidate retained stale composite equality state")
	}
	if _, ok, got := iterator.Next(NewEvaluationContext()); got != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}


// An allocated composite-key cache remains retained memory even before its
// first key slot is populated. A retry with a different EvaluationContext must
// transfer that allocation's reservation instead of leaving it charged to the
// context that encountered the transient field failure.
func TestJoinSemanticFallbackTransfersEmptyProbeCacheOnRetry(t *testing.T) {
	firstOwner := NewEvaluationContextWithLimits(nil, 4096, 4096)
	retryOwner := NewEvaluationContextWithLimits(nil, 4096, 4096)
	cacheBytes, err := tableJoinProbeKeyCacheBytes(1)
	if err != nil {
		t.Fatal(err)
	}
	reservation := newRetainedByteReservation(firstOwner)
	if err := reservation.Reserve(cacheBytes); err != nil {
		t.Fatalf("reserve probe cache: %v", err)
	}

	fieldCalls := 0
	left := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return ListValue(NumberFromInt64(7)), nil
		})},
	})
	right := mustRecord(t, RecordField{
		Name: "key2", Value: ListValue(NumberFromInt64(7)),
	})
	iterator := &streamJoinIterator{
		leftKeys:                         []string{"key"},
		rightKeys:                        []string{"key2"},
		currentLeft:                      left,
		fallbackLeftKeyValues:            make([]Value, 1),
		fallbackLeftKeyValueReady:        make([]bool, 1),
		fallbackLeftKeyValuesReservation: reservation,
	}

	if equal, err := iterator.compareFallbackCandidate(right, firstOwner); !errors.Is(err, ErrEvaluationByteLimit) || equal {
		t.Fatalf("initial compareFallbackCandidate = (%t, %v), want transient field budget failure", equal, err)
	}
	if iterator.fallbackLeftKeyValueReady[0] {
		t.Fatal("probe cache slot became ready despite the transient field failure")
	}
	if got := firstOwner.BytesConsumed(); got != cacheBytes {
		t.Fatalf("original context retained %d bytes after first failure, want cache charge %d", got, cacheBytes)
	}

	equal, err := iterator.compareFallbackCandidate(right, retryOwner)
	if err != nil || !equal {
		t.Fatalf("retry compareFallbackCandidate = (%t, %v), want equal", equal, err)
	}
	if fieldCalls != 2 {
		t.Fatalf("left key field calls = %d, want failed call plus retry", fieldCalls)
	}
	if got := firstOwner.BytesConsumed(); got != 0 {
		t.Fatalf("original context retained %d bytes after retry, want 0", got)
	}
	if got := retryOwner.BytesConsumed(); got != cacheBytes {
		t.Fatalf("retry context retained %d bytes, want cache charge %d", got, cacheBytes)
	}
	if reservation.Context() != retryOwner {
		t.Fatal("empty probe-cache reservation did not transfer to retry context")
	}

	if err := iterator.clearFallbackLeftKeyValues(); err != nil {
		t.Fatalf("release probe cache: %v", err)
	}
	if got := retryOwner.BytesConsumed(); got != 0 {
		t.Fatalf("retry context retained %d bytes after cache release, want 0", got)
	}
}


func TestJoinSemanticFallbackDoesNotTransferProbeCacheToCanceledContext(t *testing.T) {
	firstOwner := NewEvaluationContextWithLimits(nil, 4096, 4096)
	cacheBytes, err := tableJoinProbeKeyCacheBytes(1)
	if err != nil {
		t.Fatal(err)
	}
	reservation := newRetainedByteReservation(firstOwner)
	if err := reservation.Reserve(cacheBytes); err != nil {
		t.Fatalf("reserve probe cache: %v", err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	canceledRetry := NewEvaluationContextWithContext(host)
	left := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(7))})
	right := mustRecord(t, RecordField{Name: "key2", Value: ListValue(NumberFromInt64(7))})
	iterator := &streamJoinIterator{
		leftKeys:                         []string{"key"},
		rightKeys:                        []string{"key2"},
		currentLeft:                      left,
		fallbackLeftKeyValues:            make([]Value, 1),
		fallbackLeftKeyValueReady:        make([]bool, 1),
		fallbackLeftKeyValuesReservation: reservation,
	}

	if equal, err := iterator.compareFallbackCandidate(right, canceledRetry); equal || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled compareFallbackCandidate = (%t, %v), want context cancellation", equal, err)
	}
	if reservation.Context() != firstOwner || reservation.Bytes() != cacheBytes {
		t.Fatal("canceled retry transferred or changed the probe-cache reservation")
	}
	if got := firstOwner.BytesConsumed(); got != cacheBytes {
		t.Fatalf("original owner bytes = %d, want %d", got, cacheBytes)
	}
	if got := canceledRetry.BytesConsumed(); got != 0 {
		t.Fatalf("canceled retry bytes = %d, want 0", got)
	}
	if iterator.pendingEqualityActive || iterator.pendingEquality != nil {
		t.Fatal("canceled retry advanced equality state before honoring cancellation")
	}
	if err := iterator.clearFallbackLeftKeyValues(); err != nil {
		t.Fatalf("release probe cache: %v", err)
	}
	if got := firstOwner.BytesConsumed(); got != 0 {
		t.Fatalf("original owner bytes after release = %d, want 0", got)
	}
}
