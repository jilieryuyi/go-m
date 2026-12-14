package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-986 covers the transient-comparer boundary when the source itself has
// a failing Close: retry must remain possible, and the close error belongs
// only to the eventual EOF/cleanup boundary.
func TestDistinctTransientComparerRetryPrecedesSourceCloseFailure(t *testing.T) {
	closeErr := errors.New("source close after retry")
	builders := []struct {
		name string
		build func(TableRowIterator, Value, Value) TableRowIterator
		distinct func(TableRowIterator) *distinctTableIterator
	}{
		{
			name: "ordinary-distinct",
			build: func(source TableRowIterator, _, comparer Value) TableRowIterator {
				return &distinctTableIterator{inner: source, comparer: comparer, seen: make(map[string]struct{})}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return it.(*distinctTableIterator) },
		},
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return &it.(*filterProjectDistinctTableIterator).distinct },
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return &it.(*filterThenProjectDistinctTableIterator).distinct },
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			base := &scriptedFusionSource{
				rows: []Value{retryTestRowWithKeep(1, true), retryTestRowWithKeep(2, true)},
				closeErr: closeErr,
			}
			predicateCalls, comparerCalls := 0, 0
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			comparer := retryTestComparer("cancel-once", func([]Value) (Value, error) {
				comparerCalls++
				if comparerCalls == 1 {
					return Value{}, context.Canceled
				}
				return LogicalValue(false), nil
			})
			iterator := builder.build(base, predicate, comparer)
			distinct := builder.distinct(iterator)
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)

			if _, ok, err := iterator.Next(ctx); err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first unique row", ok, err)
			}
			retained := distinct.resourceReservation
			if retained == nil || retained.Bytes() <= tableHashIndexBaseBytes {
				t.Fatalf("retained reservation=%v, want retained hash-index state", retained)
			}

			if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("interrupted comparer Next: ok=%t err=%v, want context.Canceled", ok, err)
			}
			// Callback argument tuples are retained after the callback returns,
			// so the transient boundary must preserve exactly the callback
			// charges accumulated so far on top of the retained index state.
			wantBytes := retained.Bytes() + distinctCallbackBytes(predicateCalls, comparerCalls)
			if base.closeCalls != 0 || ctx.BytesConsumed() != wantBytes {
				t.Fatalf("transient boundary closed/released state: closes=%d bytes=%d want=%d",
					base.closeCalls, ctx.BytesConsumed(), wantBytes)
			}

			row, ok, err := iterator.Next(ctx)
			if err != nil || !ok {
				t.Fatalf("retry Next: ok=%t err=%v, want second unique row", ok, err)
			}
			id, found := row.Field("id")
			if !found || id.String() != "2" {
				t.Fatalf("retry row id=%v found=%t, want 2", id, found)
			}
			// The plain distinct builder receives a predicate it never invokes,
			// so only the fused builders evaluate the RowFilter.
			wantPredicates := 2
			if builder.name == "ordinary-distinct" {
				wantPredicates = 0
			}
			if comparerCalls != 2 || predicateCalls != wantPredicates || base.nextCalls != 2 {
				t.Fatalf("callback/source calls comparer=%d predicate=%d next=%d, want 2/%d/2",
					comparerCalls, predicateCalls, base.nextCalls, wantPredicates)
			}

			if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, closeErr) {
				t.Fatalf("EOF Next: ok=%t err=%v, want source close error", ok, err)
			}
			// Index state is refunded at EOF, but every callback tuple charge is
			// permanent, so the context keeps exactly the accumulated tuples.
			wantEOFBytes := distinctCallbackBytes(predicateCalls, comparerCalls)
			if base.closeCalls != 1 || ctx.BytesConsumed() != wantEOFBytes {
				t.Fatalf("EOF cleanup: close calls=%d bytes=%d, want 1/%d", base.closeCalls, ctx.BytesConsumed(), wantEOFBytes)
			}
			if err := iterator.Close(); !errors.Is(err, closeErr) {
				t.Fatalf("Close after EOF: %v, want cached close error", err)
			}
			if base.closeCalls != 1 {
				t.Fatalf("repeated Close called source %d times, want once", base.closeCalls)
			}
		})
	}
}
