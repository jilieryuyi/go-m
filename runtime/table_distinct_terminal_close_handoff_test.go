package runtime

import (
	"errors"
	"strings"
	"testing"
)

// distinctCloseErrorSource exposes a source cleanup failure without changing
// the row/error behavior of the wrapped iterator.
type distinctCloseErrorSource struct {
	inner      TableRowIterator
	closeErr   error
	closeCalls int
}

func (s *distinctCloseErrorSource) Next(context *EvaluationContext) (Value, bool, error) {
	return s.inner.Next(context)
}

func (s *distinctCloseErrorSource) Close() error {
	s.closeCalls++
	innerErr := s.inner.Close()
	return errors.Join(innerErr, s.closeErr)
}

// tableIteratorCleanupPending reports that this wrapper owns nothing after the
// first Close: its only resource is the wrapped iterator, which it closes
// unconditionally. Without the marker the owner keeps it alive and replays the
// failing Close on every later Close call.
func (s *distinctCloseErrorSource) tableIteratorCleanupPending() bool { return false }

// P10-985 verifies that a terminal comparer panic and source-close failure both
// survive Distinct failure cleanup after retained budget ownership is handed off.
func TestDistinctTerminalComparerAndCloseErrorsReleaseLatestBudgetOwner(t *testing.T) {
	comparerErr := errors.New("terminal distinct comparer failure")
	closeErr := errors.New("distinct source close failure")
	builders := []struct {
		name               string
		build              func(TableRowIterator, Value, Value) TableRowIterator
		distinct           func(TableRowIterator) *distinctTableIterator
		wantPredicateCalls int
	}{
		{
			name: "ordinary-distinct",
			build: func(source TableRowIterator, _, comparer Value) TableRowIterator {
				return &distinctTableIterator{inner: source, comparer: comparer, seen: make(map[string]struct{})}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return it.(*distinctTableIterator) },
		},
		{
			name: "project-distinct",
			build: func(source TableRowIterator, _, comparer Value) TableRowIterator {
				return &projectDistinctTableIterator{
					inner: source, names: []string{"id"},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator {
				return &it.(*projectDistinctTableIterator).distinct
			},
		},
		{
			name:               "project-filter-distinct",
			wantPredicateCalls: 2,
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator {
				return &it.(*filterProjectDistinctTableIterator).distinct
			},
		},
		{
			name:               "filter-project-distinct",
			wantPredicateCalls: 2,
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator {
				return &it.(*filterThenProjectDistinctTableIterator).distinct
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			base := &scriptedFusionSource{rows: []Value{
				retryTestRowWithKeep(1, true),
				retryTestRowWithKeep(2, true),
			}}
			source := &distinctCloseErrorSource{inner: base, closeErr: closeErr}
			predicateCalls, comparerCalls := 0, 0
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			comparer := retryTestComparer("terminal-comparer", func([]Value) (Value, error) {
				comparerCalls++
				panic(comparerErr)
			})
			iterator := builder.build(source, predicate, comparer)
			distinct := builder.distinct(iterator)

			firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			if _, ok, err := iterator.Next(firstContext); err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first unique row", ok, err)
			}
			retained := distinct.resourceReservation
			if retained == nil || retained.Bytes() <= tableHashIndexBaseBytes {
				t.Fatalf("retained reservation=%v, want retained fallback bytes", retained)
			}

			secondContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			if _, ok, err := iterator.Next(secondContext); ok ||
				!errors.Is(err, closeErr) || !strings.Contains(err.Error(), comparerErr.Error()) {
				t.Fatalf("terminal Next: ok=%t err=%v, want comparer panic and close errors", ok, err)
			}
			if got, want := firstContext.BytesConsumed()+secondContext.BytesConsumed(), distinctCallbackBytes(predicateCalls, comparerCalls); got != want {
				t.Fatalf("terminal cleanup leaked retained budget: first=%d second=%d want total callbacks=%d",
					firstContext.BytesConsumed(), secondContext.BytesConsumed(), want)
			}
			if distinct.resourceReservation != nil || len(distinct.fallback) != 0 ||
				distinct.hasPendingRow || distinct.hasPendingCompositeKey || distinct.pendingEquality != nil {
				t.Fatalf("Distinct state survived failure: reservation=%v fallback=%d row=%t composite=%t equality=%v",
					distinct.resourceReservation, len(distinct.fallback), distinct.hasPendingRow,
					distinct.hasPendingCompositeKey, distinct.pendingEquality)
			}
			if predicateCalls != builder.wantPredicateCalls || comparerCalls != 1 || base.nextCalls != 2 || source.closeCalls != 1 {
				t.Fatalf("calls predicate/comparer/source-next/source-close=%d/%d/%d/%d, want %d/1/2/1",
					predicateCalls, comparerCalls, base.nextCalls, source.closeCalls, builder.wantPredicateCalls)
			}
			closeResult := iterator.Close()
			if !errors.Is(closeResult, closeErr) {
				t.Fatalf("Close after terminal failure=%v, want cached close error", closeResult)
			}
			if errors.Is(closeResult, comparerErr) {
				t.Fatalf("Close after terminal comparer failure replayed the already-reported operation error: %v", closeResult)
			}
			_, replayOK, replayErr := iterator.Next(NewEvaluationContext())
			if replayOK || replayErr == nil || !strings.Contains(replayErr.Error(), comparerErr.Error()) || !errors.Is(replayErr, closeErr) {
				t.Fatalf("closed Next replay=(ok=%t, err=%v), want original comparer and close diagnostics", replayOK, replayErr)
			}
			if source.closeCalls != 1 || firstContext.BytesConsumed()+secondContext.BytesConsumed() != distinctCallbackBytes(predicateCalls, comparerCalls) {
				t.Fatalf("repeated cleanup changed state: close calls=%d budgets=%d/%d",
					source.closeCalls, firstContext.BytesConsumed(), secondContext.BytesConsumed())
			}
		})
	}
}
