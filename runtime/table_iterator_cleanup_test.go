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
