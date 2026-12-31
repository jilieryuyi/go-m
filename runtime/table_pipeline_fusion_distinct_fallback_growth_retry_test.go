package runtime

import (
	"errors"
	"fmt"
	"testing"
	"unsafe"
)

// P10-982 verifies that a failed fallback-index growth reservation leaves the
// fused Distinct candidate and comparison cursor intact across context transfer.
func TestFusedDistinctFallbackGrowthBudgetFailureResumesWithoutRecompare(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, Value, Value) TableRowIterator
		distinct func(TableRowIterator) *distinctTableIterator
	}{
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

	// Mirror the retained index reservations for the first two fallback entries;
	// the third entry's growth reservation is the one the limited budget rejects.
	capacity := 0
	indexBudget := tableHashIndexBaseBytes
	for count := 1; count <= 2; count++ {
		nextCapacity, slack := tableSliceGrowthSlack(capacity, count, int64(unsafe.Sizeof(Value{})))
		indexBudget += distinctFallbackEntryBytes + slack
		capacity = nextCapacity
	}
	_, slackBytes := tableSliceGrowthSlack(capacity, 3, int64(unsafe.Sizeof(Value{})))
	growthBytes := distinctFallbackEntryBytes + slackBytes
	// Predicate argument tuples are refunded after each committed decision.
	// Comparer tuples remain cumulative work on the invoking context.
	callbackBytes := distinctCallbackBytes(0, 3)
	preGrowth := indexBudget + callbackBytes
	totalBudget := preGrowth + growthBytes
	if totalBudget <= tableHashIndexBaseBytes {
		t.Fatalf("calculated total budget=%d, want index and fallback reservations", totalBudget)
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			source := &scriptedFusionSource{rows: []Value{
				retryTestRowWithKeep(1, true),
				retryTestRowWithKeep(2, true),
				retryTestRowWithKeep(3, true),
			}}
			predicateCalls, comparerCalls := 0, 0
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			comparer := retryTestComparer("always-distinct", func([]Value) (Value, error) {
				comparerCalls++
				return LogicalValue(false), nil
			})
			iterator := builder.build(source, predicate, comparer)
			defer iterator.Close()
			distinct := builder.distinct(iterator)

			limited := NewEvaluationContextWithLimits(nil, 100, totalBudget-1)
			for wantID := 1; wantID <= 2; wantID++ {
				row, ok, err := iterator.Next(limited)
				if err != nil || !ok {
					t.Fatalf("Next row %d: ok=%t err=%v", wantID, ok, err)
				}
				id, _ := row.Field("id")
				if id.String() != string(rune('0'+wantID)) {
					t.Fatalf("output id=%s, want %d", id, wantID)
				}
			}

			retainedBeforeFailure := distinct.resourceReservation.Bytes()
			if retainedBeforeFailure != indexBudget {
				t.Fatalf("retained index before growth=%d, want %d", retainedBeforeFailure, indexBudget)
			}
			callbackBytesBeforeThirdRow := distinctCallbackBytes(0, 1)
			budgetBeforeThirdRow := indexBudget + callbackBytesBeforeThirdRow
			if consumedBeforeGrowth := limited.BytesConsumed(); consumedBeforeGrowth != budgetBeforeThirdRow {
				t.Fatalf("budget before third row=%d, want retained index plus first two rows' callback tuples=%d (index=%d callback=%d limit=%d finalCallbacks=%d growth=%d)",
					consumedBeforeGrowth, budgetBeforeThirdRow, indexBudget, callbackBytesBeforeThirdRow,
					totalBudget-1, callbackBytes, growthBytes)
			}
			_, thirdOK, thirdErr := iterator.Next(limited)
			if thirdOK || !errors.Is(thirdErr, ErrEvaluationByteLimit) {
				t.Fatalf("third Next: ok=%t err=%v, consumed=%d limit=%d preGrowth=%d growth=%d retained=%d fallback=%d index=%d cursor=%d pendingDecision=%t pendingComposite=%t predicate=%d comparer=%d source=%d, want fallback growth budget failure",
					thirdOK, thirdErr, limited.BytesConsumed(), totalBudget-1, preGrowth, growthBytes,
					distinct.resourceReservation.Bytes(), len(distinct.fallback), distinct.index,
					distinct.fallbackCursor, distinct.hasPendingDecision, distinct.hasPendingCompositeKey,
					predicateCalls, comparerCalls, source.nextCalls)
			}
			if len(distinct.fallback) != 2 || distinct.index != 2 || distinct.fallbackCursor != 2 {
				t.Fatalf("state after failed growth: fallback=%d index=%d cursor=%d, want 2/2/2",
					len(distinct.fallback), distinct.index, distinct.fallbackCursor)
			}
			if distinct.hasPendingDecision || !distinct.hasPendingCompositeKey {
				t.Fatalf("pending state after failed growth: decision=%t composite=%t, want false/true",
					distinct.hasPendingDecision, distinct.hasPendingCompositeKey)
			}
			if predicateCalls != 3 || comparerCalls != 3 || source.nextCalls != 3 {
				t.Fatalf("calls after failed growth: predicate=%d comparer=%d source=%d, want 3/3/3",
					predicateCalls, comparerCalls, source.nextCalls)
			}
			// The rejected growth request is not charged, so the context keeps the
			// retained index plus the permanent comparer argument tuples.
			if limited.BytesConsumed() != preGrowth {
				t.Fatalf("failed growth changed charged bytes: got %d want %d",
					limited.BytesConsumed(), preGrowth)
			}

			retry := NewEvaluationContextWithLimits(nil, 100, totalBudget)
			row, ok, err := iterator.Next(retry)
			if err != nil || !ok {
				t.Fatalf("retry after growth failure: ok=%t err=%v, want third row", ok, err)
			}
			id, _ := row.Field("id")
			if id.String() != "3" {
				t.Fatalf("retried output id=%s, want 3", id)
			}
			if len(distinct.fallback) != 3 || distinct.index != 3 || distinct.fallbackCursor != 0 {
				t.Fatalf("state after retry: fallback=%d index=%d cursor=%d, want 3/3/0",
					len(distinct.fallback), distinct.index, distinct.fallbackCursor)
			}
			if predicateCalls != 3 || comparerCalls != 3 || source.nextCalls != 3 {
				t.Fatalf("retry repeated completed work: predicate=%d comparer=%d source=%d, want unchanged 3/3/3",
					predicateCalls, comparerCalls, source.nextCalls)
			}
			// The transfer moves only the retained index; the previous owner keeps
			// the callback tuples charged while it drove the iterator.
			if limited.BytesConsumed() != callbackBytes || retry.BytesConsumed() != indexBudget+growthBytes {
				var callbackOwners []string
				for index, token := range distinct.callbackArgumentReservations {
					callbackOwners = append(callbackOwners, fmt.Sprintf("token[%d]=%p/%d", index, token.Context(), token.Bytes()))
				}
				t.Fatalf("charges after transfer: limited=%d retry=%d, want %d/%d; distinct callbacks: %v; index owner=%p index bytes=%d",
					limited.BytesConsumed(), retry.BytesConsumed(), callbackBytes, indexBudget+growthBytes,
					callbackOwners, distinct.resourceReservation.Context(), distinct.resourceReservation.Bytes())
			}

			if _, ok, err := iterator.Next(retry); err != nil || ok {
				t.Fatalf("EOF Next: ok=%t err=%v, want clean EOF", ok, err)
			}
			if retry.BytesConsumed() != 0 {
				t.Fatalf("EOF retained %d bytes, want all Distinct reservations released", retry.BytesConsumed())
			}
		})
	}
}
