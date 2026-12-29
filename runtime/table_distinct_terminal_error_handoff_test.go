package runtime

import (
	"errors"
	"strings"
	"testing"
)

// P10-984 compares ordinary and fused Distinct cleanup when a comparer
// panics terminally after retained fallback state changes context owner.
func TestDistinctTerminalComparerPanicReleasesLatestBudgetOwner(t *testing.T) {
	terminalErr := errors.New("terminal distinct comparer failure")
	builders := []struct {
		name     string
		build    func(TableRowIterator, Value, Value) TableRowIterator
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
			distinct: func(it TableRowIterator) *distinctTableIterator {
				return &it.(*filterProjectDistinctTableIterator).distinct
			},
		},
		{
			name: "filter-project-distinct",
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
			// Fused builders run one Filter predicate per source row; the plain
			// Distinct builder ignores the predicate entirely.
			filtered := builder.name != "ordinary-distinct"
			wantPredicates := 0
			if filtered {
				wantPredicates = 2
			}
			source := &scriptedFusionSource{rows: []Value{
				retryTestRowWithKeep(1, true),
				retryTestRowWithKeep(2, true),
			}}
			predicateCalls, comparerCalls := 0, 0
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			comparer := retryTestComparer("terminal-comparer", func([]Value) (Value, error) {
				comparerCalls++
				panic(terminalErr)
			})
			iterator := builder.build(source, predicate, comparer)
			distinct := builder.distinct(iterator)

			firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			first, ok, err := iterator.Next(firstContext)
			if err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first unique row", ok, err)
			}
			firstID, found := first.Field("id")
			if !found || firstID.String() != "1" {
				t.Fatalf("first row id=%v found=%t, want 1", firstID, found)
			}
			retained := distinct.resourceReservation
			if retained == nil || retained.Bytes() <= tableHashIndexBaseBytes {
				t.Fatalf("retained reservation=%v, want hash index and fallback entry", retained)
			}
			// Retained index bytes plus the Filter predicate tuple that ran for
			// this row; the retained reservation itself never covers callbacks.
			if got, want := firstContext.BytesConsumed(), retained.Bytes()+distinctCallbackBytes(predicateCalls, 0); got != want {
				t.Fatalf("first context bytes=%d, reservation=%d callbacks=%d, want %d",
					got, retained.Bytes(), distinctCallbackBytes(predicateCalls, 0), want)
			}

			secondContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			// Retained budget moves to secondContext, so the first context must
			// be refunded while the terminal path refunds the new owner. Only
			// the permanent callback-tuple charges remain on either context.
			if _, ok, err := iterator.Next(secondContext); ok || err == nil || !strings.Contains(err.Error(), terminalErr.Error()) {
				t.Fatalf("terminal Next: ok=%t err=%v, want comparer panic", ok, err)
			}
			if got, want := firstContext.BytesConsumed()+secondContext.BytesConsumed(), distinctCallbackBytes(predicateCalls, comparerCalls); got != want {
				t.Fatalf("terminal error leaked retained budget: first=%d second=%d want total callbacks=%d",
					firstContext.BytesConsumed(), secondContext.BytesConsumed(), want)
			}
			if distinct.resourceReservation != nil || len(distinct.fallback) != 0 ||
				distinct.hasPendingRow || distinct.hasPendingCompositeKey || distinct.pendingEquality != nil {
				t.Fatalf("terminal error retained Distinct state: reservation=%v fallback=%d row=%t composite=%t equality=%v",
					distinct.resourceReservation, len(distinct.fallback), distinct.hasPendingRow,
					distinct.hasPendingCompositeKey, distinct.pendingEquality)
			}
			retainedBytes := distinctCallbackBytes(predicateCalls, comparerCalls)
			if predicateCalls != wantPredicates || comparerCalls != 1 || source.nextCalls != 2 {
				t.Fatalf("callback/source counts=%d/%d/%d, want %d/1/2",
					predicateCalls, comparerCalls, source.nextCalls, wantPredicates)
			}
			// Distinct caches the terminal operation error, so an explicit Close
			// replays it alongside any cleanup diagnostic.
			if err := iterator.Close(); err == nil || !strings.Contains(err.Error(), terminalErr.Error()) {
				t.Fatalf("Close after terminal panic=%v, want cached terminal panic", err)
			}
			// Callback tuples are permanent charges, so cleanup must not refund
			// them a second time.
			if got := firstContext.BytesConsumed() + secondContext.BytesConsumed(); got != retainedBytes {
				t.Fatalf("repeated cleanup changed budget: total=%d want %d (first=%d second=%d)",
					got, retainedBytes, firstContext.BytesConsumed(), secondContext.BytesConsumed())
			}
		})
	}
}

var errDistinctTerminalClose = errors.New("distinct source close failed")

type distinctTerminalSource struct {
	row        Value
	err        error
	nextCalls  int
	closeCalls int
}

func (it *distinctTerminalSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	if it.err != nil {
		return Value{}, false, it.err
	}
	return Value{}, false, nil
}

func (it *distinctTerminalSource) Close() error {
	it.closeCalls++
	return errDistinctTerminalClose
}

func (it *distinctTerminalSource) tableIteratorCleanupPending() bool { return false }

func TestDistinctPermanentKeyErrorClosesSourceAndCachesTerminalResult(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	sourceErr := errors.New("source read failed")
	source := &distinctTerminalSource{row: row, err: sourceErr}
	iterator := &distinctTableIterator{inner: source, keyNames: []string{"missing"}}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil || !errors.Is(err, ErrTypeMismatch) || !errors.Is(err, errDistinctTerminalClose) {
		t.Fatalf("first Next = (ok=%t, err=%v), want permanent key error joined with close failure", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || retryErr == nil || retryErr.Error() != err.Error() {
		t.Fatalf("Next after terminal error = (ok=%t, err=%v), want cached terminal error", ok, retryErr)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls after terminal retry: Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
	}
}
