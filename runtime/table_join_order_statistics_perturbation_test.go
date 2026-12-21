package runtime

import (
	"fmt"
	"testing"
)

// TestJoinOrderStatisticsPerturbationRegret measures how bounded Join search
// responds to controlled NDV and skew-statistics errors. Each perturbed input
// gets its own exhaustive oracle; regret is not assumed to vary monotonically.
func TestJoinOrderStatisticsPerturbationRegret(t *testing.T) {
	const relationCount = 8
	type perturbation struct {
		name string
		ndvNumerator uint64
		ndvDenominator uint64
		frequencyNumerator uint64
		frequencyDenominator uint64
	}
	profiles := []perturbation{
		{name: "accurate", ndvNumerator: 1, ndvDenominator: 1, frequencyNumerator: 1, frequencyDenominator: 1},
		{name: "ndv_underestimated_2x", ndvNumerator: 1, ndvDenominator: 2, frequencyNumerator: 1, frequencyDenominator: 1},
		{name: "ndv_underestimated_4x", ndvNumerator: 1, ndvDenominator: 4, frequencyNumerator: 1, frequencyDenominator: 1},
		{name: "ndv_overestimated_2x", ndvNumerator: 2, ndvDenominator: 1, frequencyNumerator: 1, frequencyDenominator: 1},
		{name: "ndv_overestimated_4x", ndvNumerator: 4, ndvDenominator: 1, frequencyNumerator: 1, frequencyDenominator: 1},
		{name: "ndv_underestimated_8x", ndvNumerator: 1, ndvDenominator: 8, frequencyNumerator: 1, frequencyDenominator: 1},
		{name: "ndv_overestimated_8x", ndvNumerator: 8, ndvDenominator: 1, frequencyNumerator: 1, frequencyDenominator: 1},
		{name: "skew_underestimated_2x", ndvNumerator: 1, ndvDenominator: 1, frequencyNumerator: 1, frequencyDenominator: 2},
		{name: "skew_underestimated_4x", ndvNumerator: 1, ndvDenominator: 1, frequencyNumerator: 1, frequencyDenominator: 4},
		{name: "skew_overestimated_2x", ndvNumerator: 1, ndvDenominator: 1, frequencyNumerator: 2, frequencyDenominator: 1},
		{name: "skew_overestimated_4x", ndvNumerator: 1, ndvDenominator: 1, frequencyNumerator: 4, frequencyDenominator: 1},
		{name: "skew_underestimated_8x", ndvNumerator: 1, ndvDenominator: 1, frequencyNumerator: 1, frequencyDenominator: 8},
		{name: "skew_overestimated_8x", ndvNumerator: 1, ndvDenominator: 1, frequencyNumerator: 8, frequencyDenominator: 1},
		{name: "conflicting_errors", ndvNumerator: 4, ndvDenominator: 1, frequencyNumerator: 1, frequencyDenominator: 4},
	}
	scale := func(value, numerator, denominator, ceiling uint64) uint64 {
		if denominator == 0 {
			panic("zero perturbation denominator")
		}
		if numerator != 0 && value > ^uint64(0)/numerator {
			return ceiling
		}
		scaled := value * numerator / denominator
		if scaled == 0 {
			scaled = 1
		}
		return minUint64(scaled, ceiling)
	}

	for profileIndex, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("perturb_%d_r%d", profileIndex, i),
					Rows: uint64(900 + i*137),
					DistinctKeys: make(map[string]uint64),
					MaxKeyFrequency: make(map[string]uint64),
				}
			}
			predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
			for left := 0; left < relationCount; left++ {
				for right := left + 1; right < relationCount; right++ {
					key := fmt.Sprintf("perturb_edge_%d_%d", left, right)
					leftNDV := uint64(18 + (left*17+right*7)%71)
					rightNDV := uint64(21 + (right*13+left*11)%67)
					leftFrequency := uint64(2 + (left*19+right*5)%43)
					rightFrequency := uint64(2 + (right*23+left*3)%47)
					relations[left].DistinctKeys[key] = scale(leftNDV, profile.ndvNumerator, profile.ndvDenominator, relations[left].Rows)
					relations[right].DistinctKeys[key] = scale(rightNDV, profile.ndvNumerator, profile.ndvDenominator, relations[right].Rows)
					relations[left].MaxKeyFrequency[key] = scale(leftFrequency, profile.frequencyNumerator, profile.frequencyDenominator, relations[left].Rows)
					relations[right].MaxKeyFrequency[key] = scale(rightFrequency, profile.frequencyNumerator, profile.frequencyDenominator, relations[right].Rows)
					predicates = append(predicates, JoinOrderPredicate{
						LeftRelation: left, RightRelation: right, LeftKey: key, RightKey: key,
					})
				}
			}

			oracle, completeOrders, _, _ := exhaustiveJoinOrderOracle(relations, predicates)
			if len(oracle.order) != relationCount {
				t.Fatalf("profile %s exhaustive oracle returned incomplete order %v", profile.name, oracle.order)
			}
			for _, capacity := range []int{0, 1, 2, 4, 8, 16, 32, 64, 128} {
				diagnostics := new(joinOrderFrontierDiagnostics)
				plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
					relations, predicates, nil, capacity, diagnostics)
				if err != nil {
					t.Fatalf("capacity %d: %v", capacity, err)
				}
				if len(plan.RelationOrder) != relationCount {
					t.Fatalf("capacity %d returned incomplete plan %v", capacity, plan.RelationOrder)
				}
				if plan.EstimatedWork < oracle.work {
					t.Fatalf("capacity %d work %d below profile oracle %d", capacity, plan.EstimatedWork, oracle.work)
				}
				if capacity == 0 && diagnostics.CapacityLimitedEvents != 0 {
					t.Fatalf("adaptive capacity reported explicit clamps: %+v", diagnostics)
				}
				// Every capacity is checked against the exhaustive oracle above.
				// Repeat deterministic execution at representative boundaries rather
				// than doubling the expensive optimizer work for all nine capacities.
				if capacity == 0 || capacity == 8 || capacity == 32 || capacity == 128 {
					repeated, repeatErr := optimizeInnerJoinOrderWithFrontierDiagnostics(
						relations, predicates, nil, capacity, new(joinOrderFrontierDiagnostics))
					if repeatErr != nil {
						t.Fatalf("capacity %d repeated optimization: %v", capacity, repeatErr)
					}
					if repeated.EstimatedWork != plan.EstimatedWork ||
						repeated.UsedHeuristic != plan.UsedHeuristic ||
						fmt.Sprint(repeated.RelationOrder) != fmt.Sprint(plan.RelationOrder) {
						t.Fatalf("capacity %d is non-deterministic: first=%+v repeated=%+v", capacity, plan, repeated)
					}
				}
				regret := plan.EstimatedWork - oracle.work
				t.Logf("profile=%s capacity=%d oracle_orders=%d oracle_work=%d work=%d regret=%d heuristic=%t peak=%d limited=%d order=%v",
					profile.name, capacity, completeOrders, oracle.work, plan.EstimatedWork,
					regret, plan.UsedHeuristic, diagnostics.PeakCandidates,
					diagnostics.CapacityLimitedEvents, plan.RelationOrder)
			}
		})
	}
}
