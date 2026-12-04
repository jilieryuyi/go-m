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
	// Materialize retains one schema estimate and two row slots (72 bytes).
	// The failed build must refund the hash header, first key/bucket entries,
	// and all other unpublished index reservations.
	if got := ctx.BytesConsumed(); got != 72 {
		t.Fatalf("bytes consumed after failed initialization = %d; want retained snapshot 72", got)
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
	left := joinTestTable(t, []TableColumn{{Name:"key"}},
		joinTestNumberRow(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(7))}))
	right := joinTestTable(t, []TableColumn{{Name:"key"}},
		joinTestNumberRow(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(7))}))
	joined, err := left.JoinLazy(right, []string{"key"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	// Materialization retains 72 bytes and the hash-index header reserves 64.
	// A 143-byte limit leaves only seven bytes for the first fallback row slot.
	limited := NewEvaluationContextWithLimits(nil, 100, 143)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next = (ok=%v, err=%v); want fallback-index budget error", ok, err)
	}
	if iterator.(*validatingTableIterator).inner.(*streamJoinIterator).initialized {
		t.Fatal("Join published an index after fallback reservation failed")
	}
	if got := limited.BytesConsumed(); got != 72 {
		t.Fatalf("bytes after failed fallback reservation = %d; want materialized snapshot 72", got)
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
