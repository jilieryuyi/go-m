package runtime

import (
	"errors"
	"strings"
	"testing"
)

// A Distinct wrapper owns two independent cleanup obligations: its upstream
// iterator and its retained-byte reservation. A failed reservation refund must
// remain retryable without repeating the upstream Close call.
func TestDistinctIteratorCloseJoinsAndRetriesIndependentCleanup(t *testing.T) {
	closeErr := errors.New("upstream close failed")
	for _, test := range []struct {
		name string
		make func(*countingTableIterator, *retainedByteReservation) TableRowIterator
	}{
		{
			name: "distinct",
			make: func(source *countingTableIterator, reservation *retainedByteReservation) TableRowIterator {
				return &distinctTableIterator{inner: source, resourceReservation: reservation}
			},
		},
		{
			name: "project distinct",
			make: func(source *countingTableIterator, reservation *retainedByteReservation) TableRowIterator {
				return &projectDistinctTableIterator{
					inner: source,
					distinct: distinctTableIterator{resourceReservation: reservation},
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			const retainedBytes int64 = 64
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(retainedBytes); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(retainedBytes) {
				t.Fatal("failed to arrange aggregate-ledger mismatch")
			}

			source := &countingTableIterator{closeErr: closeErr}
			iterator := test.make(source, reservation)
			firstErr := iterator.Close()
			if !errors.Is(firstErr, closeErr) {
				t.Fatalf("first Close error = %v, want upstream close error", firstErr)
			}
			if firstErr == nil || !strings.Contains(firstErr.Error(), "release") {
				t.Fatalf("first Close error = %v, want joined reservation refund error", firstErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
			}
			if reservation.Bytes() != retainedBytes || reservation.Context() != ctx {
				t.Fatal("failed refund must retain the reservation owner token")
			}

			if err := ctx.consumeBytes(retainedBytes); err != nil {
				t.Fatalf("restore aggregate ledger for retry: %v", err)
			}
			retryErr := iterator.Close()
			if !errors.Is(retryErr, closeErr) {
				t.Fatalf("retry Close error = %v, want persistent upstream close error", retryErr)
			}
			if retryErr != nil && strings.Contains(retryErr.Error(), "retained resource release") {
				t.Fatalf("retry Close still reports a reservation refund failure: %v", retryErr)
			}
			if reservation.Bytes() != 0 || reservation.Context() != nil {
				t.Fatal("successful retry did not release the reservation")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
			}
		})
	}
}


// P10-1959: temporary working-set refunds are independent from upstream
// Close errors. A failed refund remains visible through Next and can be
// retried without replaying the upstream Close call.
func TestWorkingSetIteratorCloseRetriesRefundWithoutCachingItAsCloseError(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, *tableWorkingSet) TableRowIterator
	}{
		{
			name: "project-filter",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &projectFilterTableIterator{inner: source, workingSet: workingSet}
			},
		},
		{
			name: "filter-project",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &filterProjectTableIterator{inner: source, workingSet: workingSet}
			},
		},
		{
			name: "transform",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &transformTableIterator{inner: source, label: "test transform", workingSet: workingSet}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			workingSet := newTableWorkingSet(ctx)
			if err := workingSet.Reserve(64); err != nil { t.Fatal(err) }
			if !ctx.releaseBytes(1) { t.Fatal("failed to arrange aggregate-ledger mismatch") }

			source := &countingTableIterator{}
			iterator := builder.build(source, workingSet)
			firstErr := iterator.Close()
			if firstErr == nil || !strings.Contains(firstErr.Error(), "working set close cleanup") {
				t.Fatalf("first Close = %v, want working-set refund failure", firstErr)
			}
			if workingSet.reservation.Bytes() != 64 {
				t.Fatalf("failed refund changed reservation bytes to %d", workingSet.reservation.Bytes())
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr == nil {
				t.Fatalf("Next after failed Close = (ok=%t, err=%v), want cleanup error", ok, nextErr)
			}
			if retryErr := iterator.Close(); retryErr == nil {
				t.Fatal("repeated Close with damaged ledger unexpectedly succeeded")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after failed retries = %d, want 1", source.closeCalls)
			}

			if err := ctx.consumeBytes(1); err != nil { t.Fatal(err) }
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close after ledger repair = %v, want successful refund", err)
			}
			if workingSet.reservation.Bytes() != 0 || workingSet.reservation.Context() != nil {
				t.Fatal("successful retry did not release working-set reservation")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want 1", source.closeCalls)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
				t.Fatalf("Next after successful cleanup retry = (ok=%t, err=%v), want EOF", ok, nextErr)
			}
		})
	}
}


// P10-1959 also keeps an independent upstream Close failure after the local
// working-set refund has been repaired.
func TestWorkingSetIteratorCloseRetryPreservesUpstreamCloseError(t *testing.T) {
	closeErr := errors.New("upstream close failed")
	builders := []struct {
		name string
		build func(TableRowIterator, *tableWorkingSet) TableRowIterator
	}{
		{"project-filter", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &projectFilterTableIterator{inner: source, workingSet: ws}
		}},
		{"filter-project", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &filterProjectTableIterator{inner: source, workingSet: ws}
		}},
		{"transform", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &transformTableIterator{inner: source, label: "test transform", workingSet: ws}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			ws := newTableWorkingSet(ctx)
			if err := ws.Reserve(64); err != nil { t.Fatal(err) }
			if !ctx.releaseBytes(1) { t.Fatal("failed to arrange aggregate-ledger mismatch") }
			source := &countingTableIterator{closeErr: closeErr}
			iterator := builder.build(source, ws)
			if err := iterator.Close(); !errors.Is(err, closeErr) || !strings.Contains(err.Error(), "working set close cleanup") {
				t.Fatalf("first Close = %v, want both upstream and refund errors", err)
			}
			if err := ctx.consumeBytes(1); err != nil { t.Fatal(err) }
			if err := iterator.Close(); !errors.Is(err, closeErr) || strings.Contains(err.Error(), "working set close cleanup") {
				t.Fatalf("retry Close = %v, want only persistent upstream error", err)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
				t.Fatalf("Next after successful refund retry = (ok=%t, err=%v), want upstream close error", ok, err)
			}
			if source.closeCalls != 1 { t.Fatalf("upstream Close calls=%d, want 1", source.closeCalls) }
		})
	}
}


// P10-1959: reaching EOF also closes the wrapper. A failed WorkingSet refund
// at that boundary must not become a permanent terminal error after retry.
func TestWorkingSetIteratorEOFRefundFailureCanRecover(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, *tableWorkingSet) TableRowIterator
	}{
		{"project-filter", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &projectFilterTableIterator{inner: source, workingSet: ws}
		}},
		{"filter-project", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &filterProjectTableIterator{inner: source, workingSet: ws}
		}},
		{"transform", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &transformTableIterator{inner: source, label: "test transform", workingSet: ws}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			ws := newTableWorkingSet(ctx)
			if err := ws.Reserve(64); err != nil { t.Fatal(err) }
			if !ctx.releaseBytes(1) { t.Fatal("failed to arrange aggregate-ledger mismatch") }
			iterator := builder.build(&sliceTableIterator{}, ws)
			if _, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "working set close cleanup") {
				t.Fatalf("Next at EOF = (ok=%t, err=%v), want retryable refund error", ok, err)
			}
			if err := ctx.consumeBytes(1); err != nil { t.Fatal(err) }
			if err := iterator.Close(); err != nil { t.Fatalf("Close after ledger repair = %v", err) }
			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
				t.Fatalf("Next after cleanup retry = (ok=%t, err=%v), want EOF", ok, err)
			}
		})
	}
}
