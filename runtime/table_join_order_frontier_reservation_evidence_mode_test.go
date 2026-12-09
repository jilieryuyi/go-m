package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestJoinOrderReservationEvidenceModeBenchmarkFixturesArePaired(t *testing.T) {
	for _, dimensions := range []struct {
		candidates int
		keys       int
	}{
		{candidates: 256, keys: 32},
		{candidates: 1024, keys: 128},
	} {
		t.Run(fmt.Sprintf("candidates_%d_keys_%d", dimensions.candidates, dimensions.keys), func(t *testing.T) {
			ndvOnly := joinOrderFrontierReservationEvidenceModeStates(dimensions.candidates, dimensions.keys, false)
			withHistogram := joinOrderFrontierReservationEvidenceModeStates(dimensions.candidates, dimensions.keys, true)
			if len(ndvOnly) != dimensions.candidates || len(withHistogram) != dimensions.candidates {
				t.Fatalf("fixture candidate count mismatch: ndv-only=%d histogram=%d", len(ndvOnly), len(withHistogram))
			}

			for candidateIndex := range ndvOnly {
				got, want := ndvOnly[candidateIndex], withHistogram[candidateIndex]
				if got.rows != want.rows || got.work != want.work ||
					got.confidenceLineage != want.confidenceLineage ||
					got.feedbackApplied != want.feedbackApplied ||
					!reflect.DeepEqual(got.order, want.order) ||
					!reflect.DeepEqual(got.distinct, want.distinct) {
					t.Fatalf("candidate %d differs outside histogram evidence", candidateIndex)
				}
				if got.maxFrequency != nil {
					t.Fatalf("NDV-only candidate %d unexpectedly has histogram evidence", candidateIndex)
				}
				if len(want.maxFrequency) != dimensions.keys {
					t.Fatalf("histogram candidate %d has %d keys, want %d", candidateIndex, len(want.maxFrequency), dimensions.keys)
				}
			}

			for keyIndex := 0; keyIndex < dimensions.keys; keyIndex++ {
				key := fmt.Sprintf("evidence-key-%05d", keyIndex)
				winnerIndex := (keyIndex*31 + keyIndex/7) % dimensions.candidates
				winner := withHistogram[winnerIndex]
				if winner.distinct[key] != winner.rows {
					t.Fatalf("key %q designated winner %d has NDV %d, want rows %d", key, winnerIndex, winner.distinct[key], winner.rows)
				}
				if winner.maxFrequency[key] != 1 {
					t.Fatalf("key %q designated winner %d has max frequency %d, want 1", key, winnerIndex, winner.maxFrequency[key])
				}
				for candidateIndex := range withHistogram {
					if candidateIndex == winnerIndex {
						continue
					}
					if withHistogram[candidateIndex].distinct[key] >= withHistogram[candidateIndex].rows {
						t.Fatalf("key %q has unexpected additional high-NDV candidate %d", key, candidateIndex)
					}
				}
			}
		})
	}
}

