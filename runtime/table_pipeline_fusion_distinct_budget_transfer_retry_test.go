package runtime

import (
	"errors"
	"testing"
)

// P10-779 verifies that fused Project/Filter/Distinct wrappers preserve the
// pending row and the previous budget owner when a context cannot accept the
// retained Distinct index, then transfer that same balance on a later retry.
func TestFusedFilterProjectDistinctBudgetTransferFailureIsRetryable(t *testing.T) {
	tests := []struct {
		name string
		build func(Value, *retainedByteReservation) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(row Value, reservation *retainedByteReservation) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: &sliceTableIterator{},
					pendingRow: row, hasPendingRow: true,
					pendingProjected: row, hasProjected: true,
					distinct: distinctTableIterator{
						initialized: true,
						seen: make(map[string]struct{}),
						hasPendingDecision: true,
						resourceReservation: reservation,
					},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(row Value, reservation *retainedByteReservation) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: &sliceTableIterator{},
					pendingRow: row, hasPendingRow: true,
					pendingProjected: row, hasProjected: true,
					distinct: distinctTableIterator{
						initialized: true,
						seen: make(map[string]struct{}),
						hasPendingDecision: true,
						resourceReservation: reservation,
					},
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			oldOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
			reservation := newRetainedByteReservation(oldOwner)
			if err := reservation.Reserve(tableHashIndexBaseBytes); err != nil {
				t.Fatal(err)
			}
			row := retryTestRow(779)
			iterator := test.build(row, reservation)

			undersized := NewEvaluationContextWithLimits(nil, 100, tableHashIndexBaseBytes-1)
			if _, ok, err := iterator.Next(undersized); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("undersized Next: ok=%t err=%v, want retained-budget transfer failure", ok, err)
			}
			if reservation.Context() != oldOwner || reservation.Bytes() != tableHashIndexBaseBytes {
				t.Fatal("failed transfer changed the reservation's original owner or amount")
			}
			if oldOwner.BytesConsumed() != tableHashIndexBaseBytes || undersized.BytesConsumed() != 0 {
				t.Fatalf("charges after failed transfer: old=%d undersized=%d, want %d/0",
					oldOwner.BytesConsumed(), undersized.BytesConsumed(), tableHashIndexBaseBytes)
			}

			retryOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
			got, ok, err := iterator.Next(retryOwner)
			if err != nil || !ok {
				t.Fatalf("retry Next: ok=%t err=%v, want pending row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "779" {
				t.Fatalf("retry row id=%v found=%t, want 779", id, found)
			}
			if reservation.Context() != retryOwner || oldOwner.BytesConsumed() != 0 {
				t.Fatal("successful retry did not transfer retained budget to the retry context")
			}
			if retryOwner.BytesConsumed() != tableHashIndexBaseBytes {
				t.Fatalf("retry owner bytes=%d, want %d", retryOwner.BytesConsumed(), tableHashIndexBaseBytes)
			}

			finalOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
			if _, ok, err := iterator.Next(finalOwner); err != nil || ok {
				t.Fatalf("EOF Next: ok=%t err=%v, want clean EOF", ok, err)
			}
			if retryOwner.BytesConsumed() != 0 || finalOwner.BytesConsumed() != 0 {
				t.Fatalf("charges after EOF cleanup: retry=%d final=%d, want 0/0",
					retryOwner.BytesConsumed(), finalOwner.BytesConsumed())
			}
			if undersized.BytesConsumed() != 0 || oldOwner.BytesConsumed() != 0 {
				t.Fatalf("stale owner charges after cleanup: old=%d undersized=%d, want 0/0",
					oldOwner.BytesConsumed(), undersized.BytesConsumed())
			}
		})
	}
}
