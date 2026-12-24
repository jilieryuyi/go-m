package runtime

import (
	"context"
	"errors"
	"testing"
)

// p1074ClosingJoinIterator exposes exact source-close counts for lifecycle assertions.
type p1074ClosingJoinIterator struct {
	rows       []Value
	index      int
	nextCalls  int
	closeCalls int
}

func (it *p1074ClosingJoinIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p1074ClosingJoinIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p1074ClosingJoinIterator) tableIteratorCleanupPending() bool { return false }

// P10-1074: explicit Close while a semantic fallback comparison is suspended
// must release the retained probe-key cache and discard every resumable cursor.
func TestStreamJoinCloseWhileFallbackComparisonIsSuspended(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	produced := 0
	leftKey := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index > 0 {
				return Value{}, false, nil
			}
			produced++
			cancel()
			return NumberFromInt64(7), true, nil
		},
	}}
	leftRow := mustRecord(t, RecordField{Name: "key", Value: leftKey})
	rightRow := mustRecord(t,
		RecordField{Name: "other", Value: ListValue(NumberFromInt64(7))},
		RecordField{Name: "tag", Value: TextValue("matched")},
	)
	source := &p1074ClosingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left:        source,
		leftKeys:    []string{"key"},
		rightKeys:   []string{"other"},
		kind:        JoinKindInner,
		leftColumns: []TableColumn{{Name: "key"}},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "other"}, {Name: "tag"}},
			rows:    []Value{rightRow},
		},
		fallbackRows: []int{0},
		hashable:     true,
	}

	owner := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(owner); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next = (ok=%t, err=%v), want cancellation during fallback comparison", ok, err)
	}
	if iterator.fallbackLeftKeyValuesReservation == nil || owner.BytesConsumed() == 0 {
		t.Fatal("suspended fallback did not retain its probe-key cache reservation")
	}
	if iterator.pendingEquality == nil || !iterator.pendingEqualityActive {
		t.Fatal("suspended fallback did not retain its equality cursor")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close suspended join: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("owner retained %d bytes after Close, want 0", got)
	}
	if iterator.fallbackLeftKeyValuesReservation != nil ||
		iterator.fallbackLeftKeyValues != nil ||
		iterator.fallbackLeftKeyValueReady != nil ||
		iterator.pendingEquality != nil ||
		iterator.pendingEqualityActive ||
		iterator.haveLeft ||
		iterator.currentLeft.kind != KindInvalid {
		t.Fatalf("Close retained suspended probe state: %+v", iterator)
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe Close calls=%d, want exactly one", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if source.closeCalls != 1 || owner.BytesConsumed() != 0 {
		t.Fatalf("repeated Close changed ownership: closeCalls=%d bytes=%d", source.closeCalls, owner.BytesConsumed())
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after explicit Close = (ok=%t, err=%v), want clean closed EOF", ok, err)
	}
	if produced != 1 || source.nextCalls != 1 {
		t.Fatalf("Close/replay repeated upstream work: generator=%d pulls=%d, want 1/1", produced, source.nextCalls)
	}
}

func TestStreamJoinCloseWhileOutputRowIsPending(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	payloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(23), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			cancel()
			return TextValue("not-published"), nil
		})},
	})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(23)})
	key, hashable, err := tableRowKey(rightRow, []string{"key"}, NewEvaluationContext())
	if err != nil || !hashable {
		t.Fatalf("build key hashable=%t err=%v", hashable, err)
	}
	source := &p1074ClosingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left:        source,
		leftKeys:    []string{"id"},
		rightKeys:   []string{"key"},
		kind:        JoinKindInner,
		strategy:    JoinStrategyHash,
		leftColumns: []TableColumn{{Name: "id"}, {Name: "payload"}},
		initialized: true,
		rightRows:   &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{rightRow}},
		buckets:     map[string][]int{key: {0}},
		hashable:    true,
	}

	// Three output fields are charged as 24 + 3*24 = 96 bytes.
	const outputBytes int64 = 96
	owner := NewEvaluationContextWithLimits(host, 100, outputBytes)
	if _, ok, got := iterator.Next(owner); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("Next = (ok=%t, err=%v), want cancellation after output construction", ok, got)
	}
	if !iterator.hasPendingOutput || iterator.outputReservation == nil {
		t.Fatal("canceled output did not retain its pending row and provisional charge")
	}
	if got := owner.BytesConsumed(); got != outputBytes {
		t.Fatalf("owner bytes=%d, want provisional output charge %d", got, outputBytes)
	}
	if payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("pre-close work payload=%d pulls=%d, want 1/1", payloadCalls, source.nextCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close pending output: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("owner retained %d bytes after Close, want provisional output refunded", got)
	}
	if iterator.outputReservation != nil || iterator.hasPendingOutput || iterator.pendingOutput.kind != KindInvalid {
		t.Fatalf("Close retained unpublished output state: reservation=%v pending=%t value=%v",
			iterator.outputReservation, iterator.hasPendingOutput, iterator.pendingOutput)
	}
	if source.closeCalls != 1 || payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("Close repeated work or source close: closes=%d payload=%d pulls=%d, want 1/1/1",
			source.closeCalls, payloadCalls, source.nextCalls)
	}
}
