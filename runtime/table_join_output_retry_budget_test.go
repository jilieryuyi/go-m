package runtime

import (
	"errors"
	"testing"
)

func TestStreamJoinOutputReservationIsNotDoubleChargedOnSameContextRetry(t *testing.T) {
	payloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(7), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 { return Value{}, ErrEvaluationByteLimit }
			return TextValue("ready"), nil
		})},
	})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})
	key, hashable, err := tableRowKey(rightRow, []string{"key"}, NewEvaluationContext())
	if err != nil || !hashable { t.Fatalf("right key hashable=%t err=%v", hashable, err) }
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: source,
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		kind: JoinKindInner,
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}},
			rows: []Value{rightRow},
		},
		buckets: map[string][]int{key: {0}},
		hashable: true,
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 72)
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient output-field error", ok, err)
	}
	if iterator.closed { t.Fatal("Join closed after transient output-field error") }
	if !iterator.haveLeft || iterator.candidateIndex != 0 {
		t.Fatalf("state after output failure: haveLeft=%t candidateIndex=%d; want retained left row and candidate 0", iterator.haveLeft, iterator.candidateIndex)
	}

	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want joined row", ok, err) }
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("payload found=%v err=%v", found, err) }
	if got, _ := payload.Text(); got != "ready" { t.Fatalf("payload=%q, want ready", got) }
	if source.nextCalls != 1 { t.Fatalf("left source pulls=%d, want exactly 1", source.nextCalls) }
	if payloadCalls != 2 { t.Fatalf("payload evaluations=%d, want 2", payloadCalls) }
	if iterator.candidateIndex != 1 { t.Fatalf("candidate cursor=%d, want 1 after successful emission", iterator.candidateIndex) }
	_ = iterator.Close()
}



func newJoinOutputRetryFixture(t *testing.T) (*streamJoinIterator, *countingJoinIterator) {
	t.Helper()
	payloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(7), nil })},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 { return Value{}, ErrEvaluationByteLimit }
			return TextValue("ready"), nil
		})},
	})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})
	key, hashable, err := tableRowKey(rightRow, []string{"key"}, NewEvaluationContext())
	if err != nil || !hashable { t.Fatalf("right key hashable=%t err=%v", hashable, err) }
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: source, leftKeys: []string{"id"}, rightKeys: []string{"key"}, kind: JoinKindInner,
		leftColumns: []TableColumn{{Name: "id"}, {Name: "payload"}},
		omitRightColumns: map[string]struct{}{"key": {}},
		initialized: true, rightRows: &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{rightRow}},
		buckets: map[string][]int{key: {0}}, hashable: true,
	}
	return iterator, source
}

func TestStreamJoinCloseRefundsUnpublishedOutputReservation(t *testing.T) {
	iterator, _ := newJoinOutputRetryFixture(t)
	ctx := NewEvaluationContextWithLimits(nil, 100, 72)
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient output-field error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 72 {
		t.Fatalf("provisional output reservation = %d; want 72", got)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close = %d; want provisional output reservation refunded", got)
	}
}

func TestStreamJoinOutputRetryMovesReservationBetweenContexts(t *testing.T) {
	iterator, source := newJoinOutputRetryFixture(t)
	first := NewEvaluationContextWithLimits(nil, 100, 72)
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient output-field error", ok, err)
	}
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 71)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry = (ok=%v, err=%v), want byte limit", ok, err)
	}
	if got := first.BytesConsumed(); got != 72 {
		t.Fatalf("failed transfer changed old context charge to %d; want 72", got)
	}
	second := NewEvaluationContext()
	row, ok, err := iterator.Next(second)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want joined row", ok, err) }
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("old context retained %d bytes; want reservation transferred away", got)
	}
	if got := second.BytesConsumed(); got != 72 {
		t.Fatalf("new context output charge = %d; want 72", got)
	}
	if source.nextCalls != 1 { t.Fatalf("left source pulls = %d; want 1", source.nextCalls) }
	if value, found := row.Field("id"); !found || value.String() != "7" {
		t.Fatalf("joined id = %v, found=%v; want 7", value, found)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := second.BytesConsumed(); got != 72 {
		t.Fatalf("bytes after Close = %d; want emitted output charge retained", got)
	}
}
