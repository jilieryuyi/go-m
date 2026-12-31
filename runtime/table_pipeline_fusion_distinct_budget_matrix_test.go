package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func fusionBudgetCallbackSlotBytes() int64 { return int64(unsafe.Sizeof(Value{})) }

func TestFusedDistinctBudgetTransferFailureAndCleanupMatrix(t *testing.T) {
	builders := []struct {
		name     string
		build    func(TableRowIterator, Value) TableRowIterator
		reserved func(TableRowIterator) int64
	}{
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicate Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner:      source,
					names:      []string{"id"},
					predicates: []Value{predicate},
					indexes:    []int{0},
					distinct:   distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
			reserved: func(it TableRowIterator) int64 {
				return it.(*filterProjectDistinctTableIterator).distinct.resourceReservation.Bytes()
			},
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, predicate Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner:      source,
					names:      []string{"id"},
					predicates: []Value{predicate},
					indexes:    []int{0},
					distinct:   distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
			reserved: func(it TableRowIterator) int64 {
				return it.(*filterThenProjectDistinctTableIterator).distinct.resourceReservation.Bytes()
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			predicateCalls := 0
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			source := &scriptedFusionSource{
				rows: []Value{retryTestRowWithKeep(901, true), retryTestRowWithKeep(902, true)},
			}
			iterator := builder.build(source, predicate)

			firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			first, ok, err := iterator.Next(firstContext)
			if err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first distinct row", ok, err)
			}
			id, found := first.Field("id")
			if !found || id.String() != "901" {
				t.Fatalf("first row id=%v found=%t, want 901", id, found)
			}
			retained := firstContext.BytesConsumed()
			reserved := builder.reserved(iterator)
			if retained <= 0 || reserved <= 0 {
				t.Fatalf("first context retained total=%d distinct reservation=%d, want positive", retained, reserved)
			}
			callbackCharge := retained - reserved
			if callbackCharge != 0 {
				t.Fatalf("first context retained %d callback bytes beyond the Distinct reservation, want predicate tuple refunded at its committed decision boundary", callbackCharge)
			}

			undersized := NewEvaluationContextWithLimits(nil, 100, reserved-1)
			if _, ok, err := iterator.Next(undersized); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("undersized transfer: ok=%t err=%v, want byte-limit error", ok, err)
			}
			if got := firstContext.BytesConsumed(); got != retained {
				t.Fatalf("old context charge=%d, want unchanged %d", got, retained)
			}
			if got := undersized.BytesConsumed(); got != 0 {
				t.Fatalf("undersized context charge=%d, want 0", got)
			}
			if source.nextCalls != 1 {
				t.Fatalf("source Next calls after failed transfer=%d, want 1", source.nextCalls)
			}

			retryContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			second, ok, err := iterator.Next(retryContext)
			if err != nil || !ok {
				t.Fatalf("retry Next: ok=%t err=%v, want second distinct row", ok, err)
			}
			id, found = second.Field("id")
			if !found || id.String() != "902" {
				t.Fatalf("retry row id=%v found=%t, want 902", id, found)
			}
			if got := firstContext.BytesConsumed(); got != callbackCharge {
				t.Fatalf("old context charge after transfer=%d, want no retained callback tuple charge %d", got, callbackCharge)
			}
			if got := retryContext.BytesConsumed(); got <= 0 {
				t.Fatalf("retry context charge=%d, want retained index bytes", got)
			}
			if source.nextCalls != 2 {
				t.Fatalf("source Next calls after successful retry=%d, want 2", source.nextCalls)
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if got := retryContext.BytesConsumed(); got != 0 {
				t.Fatalf("retry context charge after Close=%d, want 0 after owner releases callback tuple", got)
			}
			if got := firstContext.BytesConsumed(); got != 0 {
				t.Fatalf("first context charge after Close=%d, want 0 after owner releases callback tuple", got)
			}
			if got := undersized.BytesConsumed(); got != 0 {
				t.Fatalf("undersized context charge after Close=%d, want 0", got)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
			}
			if predicateCalls != 2 {
				t.Fatalf("predicate calls=%d, want exactly two", predicateCalls)
			}
		})
	}
}
