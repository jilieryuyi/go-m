package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-780: once Join has constructed an output row, repeated context changes
// must transfer its provisional output reservation transactionally. A failed
// transfer must retain the pending row and its original owner.
func TestStreamJoinPendingOutputReservationSurvivesRepeatedFailedTransfers(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	payloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(31), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("retained-output"), nil
		})},
	})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(31)})
	key, hashable, err := tableRowKey(rightRow, []string{"key"}, NewEvaluationContext())
	if err != nil || !hashable {
		t.Fatalf("build key hashable=%t err=%v", hashable, err)
	}
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: source,
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		kind: JoinKindInner,
		leftColumns: []TableColumn{{Name: "id"}, {Name: "payload"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}},
			rows: []Value{rightRow},
		},
		buckets: map[string][]int{key: {0}},
		hashable: true,
	}

	// The three-column output estimate is 24 + 3*24 = 96 bytes.
	const outputBytes int64 = 96
	firstOwner := NewEvaluationContextWithLimits(host, 100, outputBytes)
	if _, ok, got := iterator.Next(firstOwner); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want cancellation after output construction", ok, got)
	}
	if !iterator.hasPendingOutput || iterator.outputReservation == nil {
		t.Fatal("canceled output construction did not retain the pending row and reservation")
	}
	if got := firstOwner.BytesConsumed(); got != outputBytes {
		t.Fatalf("first owner bytes=%d, want provisional output charge %d", got, outputBytes)
	}
	if payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("initial work: payload=%d source pulls=%d, want 1/1", payloadCalls, source.nextCalls)
	}

	for attempt := 1; attempt <= 2; attempt++ {
		tooSmall := NewEvaluationContextWithLimits(nil, 100, outputBytes-1)
		if _, ok, got := iterator.Next(tooSmall); ok || !errors.Is(got, ErrEvaluationByteLimit) {
			t.Fatalf("undersized retry %d: ok=%t err=%v, want byte-limit error", attempt, ok, got)
		}
		if got := firstOwner.BytesConsumed(); got != outputBytes {
			t.Fatalf("first owner after failed retry %d=%d, want unchanged %d", attempt, got, outputBytes)
		}
		if got := tooSmall.BytesConsumed(); got != 0 {
			t.Fatalf("undersized owner %d retained %d bytes, want 0", attempt, got)
		}
		if !iterator.hasPendingOutput || iterator.candidateIndex != 0 {
			t.Fatalf("failed retry %d changed pending output/candidate: pending=%t candidate=%d",
				attempt, iterator.hasPendingOutput, iterator.candidateIndex)
		}
	}

	finalOwner := NewEvaluationContextWithLimits(nil, 100, outputBytes)
	row, ok, got := iterator.Next(finalOwner)
	if got != nil || !ok {
		t.Fatalf("successful retry: ok=%t err=%v, want retained output row", ok, got)
	}
	if iterator.hasPendingOutput || iterator.candidateIndex != 1 {
		t.Fatalf("successful commit state: pending=%t candidate=%d, want false/1",
			iterator.hasPendingOutput, iterator.candidateIndex)
	}
	if firstOwner.BytesConsumed() != 0 || finalOwner.BytesConsumed() != outputBytes {
		t.Fatalf("successful transfer charges: old=%d new=%d, want 0/%d",
			firstOwner.BytesConsumed(), finalOwner.BytesConsumed(), outputBytes)
	}
	for name, want := range map[string]string{"id": "31", "payload": "retained-output", "key": "31"} {
		value, found, fieldErr := row.FieldWithContext(name, finalOwner)
		got := value.String()
		if name == "payload" { got, _ = value.Text() }
		if fieldErr != nil || !found || got != want {
			t.Fatalf("output %s=(%v, found=%t, err=%v), want %q", name, value, found, fieldErr, want)
		}
	}
	if payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("successful retry repeated work: payload=%d source pulls=%d, want 1/1",
			payloadCalls, source.nextCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// The output row has escaped to the caller; its charge is detached from
	// the iterator and remains owned by the consumer's EvaluationContext.
	if got := finalOwner.BytesConsumed(); got != outputBytes {
		t.Fatalf("final owner after Close=%d, want emitted output charge %d", got, outputBytes)
	}
}
