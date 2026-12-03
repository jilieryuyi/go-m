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
		rows:    []Value{rightRow},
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
	// Materialize retains one schema estimate and one row slot (24 bytes each).
	// The failed 64-byte hash-index header must have been refunded.
	if got := ctx.BytesConsumed(); got != 48 {
		t.Fatalf("bytes consumed after failed initialization = %d; want retained snapshot 48", got)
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
