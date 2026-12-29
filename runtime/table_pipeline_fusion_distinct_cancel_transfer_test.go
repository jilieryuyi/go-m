package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestFusedDistinctBudgetTransferAcrossCanceledContext(t *testing.T) {
	builders := []struct {
		name string
		build func(Value, *retainedByteReservation, *retainedByteReservation) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(row Value, reservation, callbackReservation *retainedByteReservation) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: &sliceTableIterator{}, names: []string{"id"},
					pendingRow: row, hasPendingRow: true,
					pendingProjected: row, hasProjected: true,
					distinct: distinctTableIterator{
						initialized: true, seen: make(map[string]struct{}),
						hasPendingDecision: true, resourceReservation: reservation,
						callbackArgumentReservations: []*retainedByteReservation{callbackReservation},
					},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(row Value, reservation, callbackReservation *retainedByteReservation) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: &sliceTableIterator{}, names: []string{"id"},
					pendingRow: row, hasPendingRow: true,
					pendingProjected: row, hasProjected: true,
					distinct: distinctTableIterator{
						initialized: true, seen: make(map[string]struct{}),
						hasPendingDecision: true, resourceReservation: reservation,
						callbackArgumentReservations: []*retainedByteReservation{callbackReservation},
					},
				}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			oldOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
			reservation := newRetainedByteReservation(oldOwner)
			if err := reservation.Reserve(tableHashIndexBaseBytes); err != nil {
				t.Fatal(err)
			}
			callbackReservation := newRetainedByteReservation(oldOwner)
			const callbackBytes int64 = 32
			if err := callbackReservation.Reserve(callbackBytes); err != nil {
				t.Fatal(err)
			}
			row := retryTestRow(881)
			iterator := builder.build(row, reservation, callbackReservation)

			host, cancel := context.WithCancel(context.Background())
			cancel()
			canceledOwner := NewEvaluationContextWithLimits(host, 100, 4096)
			if _, ok, err := iterator.Next(canceledOwner); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled Next: ok=%t err=%v, want context.Canceled", ok, err)
			}
			if reservation.Context() != canceledOwner {
				t.Fatalf("budget was not transferred before cancellation: token owner=%p old=%p canceled=%p token bytes=%d old balance=%d canceled balance=%d",
					reservation.Context(), oldOwner, canceledOwner, reservation.Bytes(), oldOwner.BytesConsumed(), canceledOwner.BytesConsumed())
			}
			if oldOwner.BytesConsumed() != callbackBytes || canceledOwner.BytesConsumed() != tableHashIndexBaseBytes {
				t.Fatalf("charges after cancellation: old=%d canceled=%d, want callback=%d/index=%d",
					oldOwner.BytesConsumed(), canceledOwner.BytesConsumed(), callbackBytes, tableHashIndexBaseBytes)
			}
			if callbackReservation.Context() != oldOwner {
				t.Fatal("callback tuple reservation moved away from its invoking context")
			}

			retryOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
			got, ok, err := iterator.Next(retryOwner)
			if err != nil || !ok {
				t.Fatalf("retry Next: ok=%t err=%v, want pending row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "881" {
				t.Fatalf("retry row id=%v found=%t, want 881", id, found)
			}
			if reservation.Context() != retryOwner {
				t.Fatal("retry did not transfer reservation away from canceled context")
			}
			if canceledOwner.BytesConsumed() != 0 || retryOwner.BytesConsumed() != tableHashIndexBaseBytes || oldOwner.BytesConsumed() != callbackBytes {
				t.Fatalf("charges after retry: old=%d canceled=%d retry=%d, want callback=%d/0/%d",
					oldOwner.BytesConsumed(), canceledOwner.BytesConsumed(), retryOwner.BytesConsumed(), callbackBytes, tableHashIndexBaseBytes)
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			for name, ctx := range map[string]*EvaluationContext{
				"canceled": canceledOwner, "retry": retryOwner,
			} {
				if got := ctx.BytesConsumed(); got != 0 {
					t.Fatalf("%s context retains %d bytes after Close, want 0", name, got)
				}
			}
			if err := callbackReservation.Release(); err != nil {
				t.Fatalf("release callback reservation: %v", err)
			}
			if oldOwner.BytesConsumed() != 0 {
				t.Fatalf("old context retains %d callback bytes after release, want 0", oldOwner.BytesConsumed())
			}
		})
	}
}
