package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStreamFullOuterJoinRetainsUnmatchedRightTailAcrossCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("right-tail"), nil
		})},
	})
	source := &countingJoinIterator{}
	iterator := &streamJoinIterator{
		left:        source,
		kind:        JoinKindFullOuter,
		leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows:    []Value{rightRow},
		},
		trackRight:   true,
		rightMatched: []bool{false},
	}

	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during unmatched-right output", ok, got)
	}
	if !iterator.leftDone || iterator.rightTailIndex != 0 || !iterator.hasPendingOutput {
		t.Fatalf("checkpoint: leftDone=%t tailIndex=%d pending=%t, want true/0/true",
			iterator.leftDone, iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("before retry: payload calls=%d source reads=%d, want 1/1", payloadCalls, source.nextCalls)
	}

	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want unmatched right row", ok, got)
	}
	for name, want := range map[string]string{"key": "9", "payload": `"right-tail"`} {
		value, found, fieldErr := row.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want {
			t.Fatalf("field %s = (%v, found=%t, err=%v), want %q", name, value, found, fieldErr, want)
		}
	}
	if iterator.rightTailIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("after retry: tailIndex=%d pending=%t, want 1/false", iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("retry repeated work: payload calls=%d source reads=%d, want 1/1", payloadCalls, source.nextCalls)
	}
	if _, ok, got := iterator.Next(NewEvaluationContext()); got != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// RightOuter shares the unmatched-build tail machinery with FullOuter, but
// has a distinct output schema: every left-side field must be null. Exercise
// cancellation while a lazy build-side payload is forced and verify the tail
// cursor advances only after the retained row is published.
func TestStreamRightOuterJoinRetainsUnmatchedRightTailAcrossCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(17), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("right-outer-tail"), nil
		})},
	})
	source := &countingJoinIterator{}
	iterator := &streamJoinIterator{
		left:        source,
		kind:        JoinKindRightOuter,
		leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows:    []Value{rightRow},
		},
		trackRight:   true,
		rightMatched: []bool{false},
		leftDone:     true,
	}

	first := NewEvaluationContextWithLimits(host, 4096, 4096)
	if _, ok, got := iterator.Next(first); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during unmatched-right output", ok, got)
	}
	if !iterator.hasPendingOutput || iterator.rightTailIndex != 0 {
		t.Fatalf("checkpoint: pending=%t tailIndex=%d, want true/0", iterator.hasPendingOutput, iterator.rightTailIndex)
	}
	if payloadCalls != 1 || source.nextCalls != 0 {
		t.Fatalf("before retry: payload calls=%d probe reads=%d, want 1/0", payloadCalls, source.nextCalls)
	}
	if got := first.BytesConsumed(); got == 0 {
		t.Fatal("canceled output did not retain its provisional reservation")
	}

	retry := NewEvaluationContextWithLimits(nil, 4096, 4096)
	row, ok, got := iterator.Next(retry)
	if got != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want unmatched right row", ok, got)
	}
	id, found, fieldErr := row.FieldWithContext("id", retry)
	if fieldErr != nil || !found || id.Kind() != KindNull {
		t.Fatalf("right-outer left id = (%v, found=%t, err=%v), want null", id, found, fieldErr)
	}
	payload, found, fieldErr := row.FieldWithContext("payload", retry)
	if fieldErr != nil || !found || payload.String() != `"right-outer-tail"` {
		t.Fatalf("right-outer payload = (%v, found=%t, err=%v), want right-outer-tail", payload, found, fieldErr)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("old output owner retained %d bytes after retry transfer, want 0", got)
	}
	if got := retry.BytesConsumed(); got == 0 {
		t.Fatal("retry context did not own the published output charge")
	}
	if iterator.rightTailIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("after retry: tailIndex=%d pending=%t, want 1/false", iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if payloadCalls != 1 || source.nextCalls != 0 {
		t.Fatalf("retry repeated work: payload calls=%d probe reads=%d, want 1/0", payloadCalls, source.nextCalls)
	}
	if _, ok, got := iterator.Next(retry); got != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := retry.BytesConsumed(); got == 0 {
		// The emitted row has escaped to the caller; its output charge must
		// survive iterator Close.
		t.Fatal("Close incorrectly refunded the escaped output row")
	}
}

func TestStreamRightOuterTailRetryResumesAfterEarlierEmission(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	payloadCalls := 0
	firstRight := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(1)},
		RecordField{Name: "payload", Value: TextValue("first")},
	)
	secondRight := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("second"), nil
		})},
	})
	iterator := &streamJoinIterator{
		left:        &countingJoinIterator{},
		kind:        JoinKindRightOuter,
		leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows:    []Value{firstRight, secondRight},
		},
		trackRight:   true,
		rightMatched: []bool{false, false},
		leftDone:     true,
	}

	firstContext := NewEvaluationContextWithLimits(host, 4096, 4096)
	firstRow, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first tail row = (ok=%t, err=%v), want first unmatched row", ok, err)
	}
	firstPayload, found, err := firstRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found || firstPayload.String() != `"first"` {
		t.Fatalf("first payload = (%v, found=%t, err=%v), want first", firstPayload, found, err)
	}
	firstEscapedBytes := firstContext.BytesConsumed()
	if firstEscapedBytes == 0 || iterator.rightTailIndex != 1 {
		t.Fatalf("after first row: bytes=%d tailIndex=%d, want positive/1", firstEscapedBytes, iterator.rightTailIndex)
	}

	if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("second tail row = (ok=%t, err=%v), want cancellation", ok, err)
	}
	if iterator.rightTailIndex != 1 || !iterator.hasPendingOutput || payloadCalls != 1 {
		t.Fatalf("canceled second row checkpoint: tailIndex=%d pending=%t payloadCalls=%d, want 1/true/1",
			iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls)
	}
	if got := firstContext.BytesConsumed(); got <= firstEscapedBytes {
		t.Fatalf("first context bytes after cancellation=%d, want escaped first row plus pending second row beyond %d",
			got, firstEscapedBytes)
	}

	secondContext := NewEvaluationContextWithLimits(nil, 4096, 4096)
	secondRow, ok, err := iterator.Next(secondContext)
	if err != nil || !ok {
		t.Fatalf("second-row retry = (ok=%t, err=%v), want retained second row", ok, err)
	}
	secondPayload, found, err := secondRow.FieldWithContext("payload", secondContext)
	if err != nil || !found || secondPayload.String() != `"second"` {
		t.Fatalf("second payload = (%v, found=%t, err=%v), want second", secondPayload, found, err)
	}
	if got := firstContext.BytesConsumed(); got != firstEscapedBytes {
		t.Fatalf("old context bytes after transfer=%d, want only first escaped row charge %d", got, firstEscapedBytes)
	}
	if got := secondContext.BytesConsumed(); got == 0 {
		t.Fatal("second context did not retain the second escaped row charge")
	}
	if iterator.rightTailIndex != 2 || iterator.hasPendingOutput || payloadCalls != 1 {
		t.Fatalf("after second row: tailIndex=%d pending=%t payloadCalls=%d, want 2/false/1",
			iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls)
	}
	if _, ok, err := iterator.Next(secondContext); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := firstContext.BytesConsumed(); got != firstEscapedBytes {
		t.Fatalf("first context bytes after Close=%d, want escaped first row charge %d", got, firstEscapedBytes)
	}
	if got := secondContext.BytesConsumed(); got == 0 {
		t.Fatal("Close refunded the second row after it escaped to the caller")
	}
}

// FullOuter must preserve the unmatched-right cursor when output admission
// fails after already-matched build rows have been skipped.
func TestStreamFullOuterTailBudgetRetryAfterMatchedRows(t *testing.T) {
	matched := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(1)},
		RecordField{Name: "payload", Value: TextValue("matched")},
	)
	unmatched := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(2)},
		RecordField{Name: "payload", Value: TextValue("unmatched")},
	)
	iterator := &streamJoinIterator{
		left:        &countingJoinIterator{},
		kind:        JoinKindFullOuter,
		leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows:    []Value{matched, unmatched},
		},
		trackRight:   true,
		rightMatched: []bool{true, false},
		leftDone:     true,
	}

	rejected := NewEvaluationContextWithLimits(nil, 1, 1)
	if _, ok, err := iterator.Next(rejected); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("budget-limited Next = (ok=%t, err=%v), want byte-limit rejection", ok, err)
	}
	if iterator.rightTailIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("after budget rejection: tailIndex=%d pending=%t, want 1/false",
			iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if got := rejected.BytesConsumed(); got != 0 {
		t.Fatalf("rejected context retained %d bytes, want 0", got)
	}

	retry := NewEvaluationContextWithLimits(nil, 4096, 4096)
	row, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want unmatched full-outer tail row", ok, err)
	}
	id, found, err := row.FieldWithContext("id", retry)
	if err != nil || !found || id.Kind() != KindNull {
		t.Fatalf("left id = (%v, found=%t, err=%v), want null", id, found, err)
	}
	payload, found, err := row.FieldWithContext("payload", retry)
	if err != nil || !found || payload.String() != `"unmatched"` {
		t.Fatalf("payload = (%v, found=%t, err=%v), want unmatched", payload, found, err)
	}
	if iterator.rightTailIndex != 2 || iterator.hasPendingOutput {
		t.Fatalf("after retry: tailIndex=%d pending=%t, want 2/false",
			iterator.rightTailIndex, iterator.hasPendingOutput)
	}
	if got := retry.BytesConsumed(); got == 0 {
		t.Fatal("retry context did not retain the emitted row charge")
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := retry.BytesConsumed(); got == 0 {
		t.Fatal("Close refunded the output row after it escaped to the caller")
	}
}
