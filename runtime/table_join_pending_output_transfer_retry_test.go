package runtime

import (
	"errors"
	"testing"
)

// A Join output row preserves lazy source fields. Exercise the output
// reservation's transactional transfer independently of payload evaluation:
// failed transfers must retain the original owner and leave the candidate
// available for a later healthy context.
func TestStreamJoinOutputReservationSurvivesRepeatedFailedTransfers(t *testing.T) {
	payloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(31), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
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
		omitRightColumns: map[string]struct{}{"key": {}},
		initialized: true,
		rightRows: &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{rightRow}},
		buckets: map[string][]int{key: {0}},
		hashable: true,
	}

	const outputBytes int64 = 72
	firstOwner := NewEvaluationContextWithLimits(nil, 100, outputBytes)
	if err := iterator.reserveOutput(firstOwner, 2); err != nil {
		t.Fatalf("initial output reservation: %v", err)
	}
	if got := firstOwner.BytesConsumed(); got != outputBytes {
		t.Fatalf("first owner bytes=%d, want %d", got, outputBytes)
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
		if iterator.candidateIndex != 0 {
			t.Fatalf("failed retry %d advanced candidate to %d; want 0", attempt, iterator.candidateIndex)
		}
		if payloadCalls != 0 {
			t.Fatalf("failed retry evaluated lazy payload %d times; want 0", payloadCalls)
		}
	}

	finalOwner := NewEvaluationContextWithLimits(nil, 100, outputBytes)
	row, ok, got := iterator.Next(finalOwner)
	if got != nil || !ok {
		t.Fatalf("successful retry: ok=%t err=%v, want joined row", ok, got)
	}
	if iterator.candidateIndex != 1 {
		t.Fatalf("successful commit candidate=%d, want 1", iterator.candidateIndex)
	}
	if firstOwner.BytesConsumed() != 0 || finalOwner.BytesConsumed() != outputBytes {
		t.Fatalf("successful transfer charges: old=%d new=%d, want 0/%d",
			firstOwner.BytesConsumed(), finalOwner.BytesConsumed(), outputBytes)
	}
	if payloadCalls != 0 || source.nextCalls != 1 {
		t.Fatalf("publication work: payload=%d source pulls=%d, want 0/1", payloadCalls, source.nextCalls)
	}
	payload, found, err := row.FieldWithContext("payload", finalOwner)
	if err != nil || !found {
		t.Fatalf("payload found=%v err=%v", found, err)
	}
	if value, _ := payload.Text(); value != "retained-output" {
		t.Fatalf("payload=%q, want retained-output", value)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload evaluations=%d, want 1 on explicit demand", payloadCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := finalOwner.BytesConsumed(); got != outputBytes {
		t.Fatalf("final owner after Close=%d, want emitted output charge %d", got, outputBytes)
	}
}
