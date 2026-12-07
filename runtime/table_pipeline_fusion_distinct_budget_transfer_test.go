package runtime

import "testing"

// P10-778: fused Filter/Project/Distinct wrappers must transfer retained
// Distinct index bytes when a retry only commits a pending decision. Such a
// retry performs no positive reservation inside accept, so transfer must
// happen at the wrapper boundary rather than relying on a later allocation.
func TestFusedFilterProjectDistinctTransfersPendingDecisionBudget(t *testing.T) {
	tests := []struct {
		name string
		build func(Value, *retainedByteReservation) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(row Value, reservation *retainedByteReservation) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					pendingRow: row, hasPendingRow: true,
					pendingProjected: row, hasProjected: true,
					distinct: distinctTableIterator{
						initialized: true,
						seen: make(map[string]struct{}),
						hasPendingDecision: true,
						pendingDuplicate: false,
						resourceReservation: reservation,
					},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(row Value, reservation *retainedByteReservation) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					pendingRow: row, hasPendingRow: true,
					pendingProjected: row, hasProjected: true,
					distinct: distinctTableIterator{
						initialized: true,
						seen: make(map[string]struct{}),
						hasPendingDecision: true,
						pendingDuplicate: false,
						resourceReservation: reservation,
					},
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			oldContext := NewEvaluationContextWithLimits(nil, 100, 4096)
			newContext := NewEvaluationContextWithLimits(nil, 100, 4096)
			reservation := newRetainedByteReservation(oldContext)
			if err := reservation.Reserve(tableHashIndexBaseBytes); err != nil {
				t.Fatal(err)
			}
			row := retryTestRow(778)
			iterator := test.build(row, reservation)

			got, ok, err := iterator.Next(newContext)
			if err != nil || !ok {
				t.Fatalf("Next: ok=%t err=%v, want pending row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "778" {
				t.Fatalf("row id=%v found=%t, want 778", id, found)
			}
			if old := oldContext.BytesConsumed(); old != 0 {
				t.Fatalf("old context retains %d bytes after retry, want 0", old)
			}
			if current := newContext.BytesConsumed(); current != tableHashIndexBaseBytes {
				t.Fatalf("new context retains %d bytes, want transferred balance %d", current, tableHashIndexBaseBytes)
			}

			if err := iterator.Close(); err != nil {
				t.Fatal(err)
			}
			if current := newContext.BytesConsumed(); current != 0 {
				t.Fatalf("new context retains %d bytes after Close, want 0", current)
			}
		})
	}
}
