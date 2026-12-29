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
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(9), nil })},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("right-tail"), nil
		})},
	})
	source := &countingJoinIterator{}
	iterator := &streamJoinIterator{
		left: source, kind: JoinKindFullOuter, leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{columns: []TableColumn{{Name: "key"}, {Name: "payload"}}, rows: []Value{rightRow}},
		trackRight: true, rightMatched: []bool{false},
	}
	ctx := NewEvaluationContextWithContext(host)
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%t, err=%v), want lazy unmatched-right row", ok, err)
	}
	if iterator.rightTailIndex != 1 || iterator.hasPendingOutput || payloadCalls != 0 || source.nextCalls != 1 {
		t.Fatalf("after publication: tailIndex=%d pending=%t payloadCalls=%d sourceReads=%d, want 1/false/0/1",
			iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls, source.nextCalls)
	}
	// Join output deliberately preserves payload thunks. Cancellation occurs
	// when the caller later demands the payload, not while Next publishes it.
	payload, found, fieldErr := row.FieldWithContext("payload", ctx)
	if !found || (fieldErr != nil && !errors.Is(fieldErr, context.Canceled)) {
		t.Fatalf("payload force = (%v, found=%t, err=%v), want completed/canceled lazy force", payload, found, fieldErr)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload calls=%d, want 1", payloadCalls)
	}
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next with canceled context = (ok=%t, err=%v), want cancellation", ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("healthy EOF retry = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
}

func TestStreamRightOuterJoinRetainsUnmatchedRightTailAcrossCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(17), nil })},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("right-outer-tail"), nil
		})},
	})
	source := &countingJoinIterator{}
	iterator := &streamJoinIterator{
		left: source, kind: JoinKindRightOuter, leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{columns: []TableColumn{{Name: "key"}, {Name: "payload"}}, rows: []Value{rightRow}},
		trackRight: true, rightMatched: []bool{false}, leftDone: true,
	}
	ctx := NewEvaluationContextWithLimits(host, 4096, 4096)
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%t, err=%v), want lazy unmatched-right row", ok, err)
	}
	if iterator.rightTailIndex != 1 || iterator.hasPendingOutput || payloadCalls != 0 || source.nextCalls != 0 {
		t.Fatalf("after publication: tailIndex=%d pending=%t payloadCalls=%d probeReads=%d, want 1/false/0/0",
			iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls, source.nextCalls)
	}
	if got := ctx.BytesConsumed(); got == 0 { t.Fatal("published output did not retain its reservation") }
	payload, found, fieldErr := row.FieldWithContext("payload", ctx)
	if !found || (fieldErr != nil && !errors.Is(fieldErr, context.Canceled)) {
		t.Fatalf("payload force = (%v, found=%t, err=%v), want completed/canceled lazy force", payload, found, fieldErr)
	}
	if payloadCalls != 1 { t.Fatalf("payload calls=%d, want 1", payloadCalls) }
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next with canceled context = (ok=%t, err=%v), want cancellation", ok, err)
	}
	retry := NewEvaluationContextWithLimits(nil, 4096, 4096)
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("healthy EOF retry = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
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
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(2), nil })},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("second"), nil
		})},
	})
	iterator := &streamJoinIterator{
		left: &countingJoinIterator{}, kind: JoinKindRightOuter, leftColumns: []TableColumn{{Name: "id"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows: []Value{firstRight, secondRight},
		},
		trackRight: true, rightMatched: []bool{false, false}, leftDone: true,
	}
	ctx := NewEvaluationContextWithLimits(host, 4096, 4096)
	firstRow, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("first tail row = (ok=%t, err=%v), want first row", ok, err) }
	firstPayload, found, err := firstRow.FieldWithContext("payload", ctx)
	if err != nil || !found || firstPayload.String() != `"first"` { t.Fatalf("first payload = (%v, found=%t, err=%v), want first", firstPayload, found, err) }
	firstEscapedBytes := ctx.BytesConsumed()
	if firstEscapedBytes == 0 || iterator.rightTailIndex != 1 { t.Fatalf("after first row: bytes=%d tailIndex=%d, want positive/1", firstEscapedBytes, iterator.rightTailIndex) }

	secondRow, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("second tail row = (ok=%t, err=%v), want lazy second row", ok, err) }
	if iterator.rightTailIndex != 2 || iterator.hasPendingOutput || payloadCalls != 0 {
		t.Fatalf("after second publication: tailIndex=%d pending=%t payloadCalls=%d, want 2/false/0", iterator.rightTailIndex, iterator.hasPendingOutput, payloadCalls)
	}
	if got := ctx.BytesConsumed(); got <= firstEscapedBytes { t.Fatalf("bytes after second output=%d, want greater than first row charge %d", got, firstEscapedBytes) }
	secondPayload, found, fieldErr := secondRow.FieldWithContext("payload", ctx)
	if !found || (fieldErr != nil && !errors.Is(fieldErr, context.Canceled)) {
		t.Fatalf("second payload = (%v, found=%t, err=%v), want completed/canceled lazy force", secondPayload, found, fieldErr)
	}
	if payloadCalls != 1 { t.Fatalf("second payload calls=%d, want 1", payloadCalls) }
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, context.Canceled) { t.Fatalf("Next with canceled context = (ok=%t, err=%v), want cancellation", ok, err) }
	retry := NewEvaluationContextWithLimits(nil, 4096, 4096)
	if _, ok, err := iterator.Next(retry); err != nil || ok { t.Fatalf("healthy EOF retry = (ok=%t, err=%v), want EOF", ok, err) }
	if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
	if got := ctx.BytesConsumed(); got < firstEscapedBytes { t.Fatalf("Close refunded escaped output charges: got %d, first row charge %d", got, firstEscapedBytes) }
}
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
