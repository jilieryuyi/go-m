package runtime

import (
	"fmt"
	"math/rand"
	"testing"
)

// TestOptimizeInnerJoinOrderGeneratedGraphRegretAgainstOracle explores small,
// connected predicate graphs that combine chains, optional chords, skewed
// relation sizes, independent edge-key NDVs, and residual selectivities.
// The exhaustive oracle provides a lower bound for each generated input;
// this test records bounded-search regret without assuming it is always zero.
func TestOptimizeInnerJoinOrderGeneratedGraphRegretAgainstOracle(t *testing.T) {
	const (
		firstSeed = 1513
		seedCount = 48
	)
	for seed := firstSeed; seed < firstSeed+seedCount; seed++ {
		t.Run(fmt.Sprintf("seed_%04d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(int64(seed)))
			relationCount := 4 + rng.Intn(3)
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				rows := uint64(300 + rng.Intn(4700))
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("r%02d", i),
					Rows: rows,
					DistinctKeys: make(map[string]uint64),
					MaxKeyFrequency: make(map[string]uint64),
				}
			}

			predicates := make([]JoinOrderPredicate, 0, relationCount*2)
			addEdge := func(left, right, edge int) {
				key := fmt.Sprintf("edge_%02d", edge)
				leftNDV := uint64(1 + rng.Intn(int(relations[left].Rows)))
				rightNDV := uint64(1 + rng.Intn(int(relations[right].Rows)))
				relations[left].DistinctKeys[key] = leftNDV
				relations[right].DistinctKeys[key] = rightNDV
				relations[left].MaxKeyFrequency[key] = maxUint64(1, relations[left].Rows/leftNDV)
				relations[right].MaxKeyFrequency[key] = maxUint64(1, relations[right].Rows/rightNDV)

				denominator := uint64(2 + rng.Intn(7))
				numerator := uint64(1 + rng.Intn(int(denominator)))
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: left,
					RightRelation: right,
					LeftKey: key,
					RightKey: key,
					ResidualSelectivityNumerator: numerator,
					ResidualSelectivityDenominator: denominator,
				})
			}

			// A chain guarantees connectedness; random non-adjacent edges
			// produce cycles and denser alternatives.
			edge := 0
			for i := 1; i < relationCount; i++ {
				addEdge(i-1, i, edge)
				edge++
			}
			for left := 0; left < relationCount; left++ {
				for right := left + 2; right < relationCount; right++ {
					if rng.Intn(3) == 0 {
						addEdge(left, right, edge)
						edge++
					}
				}
			}

			oracle, completeOrders, _, _ := exhaustiveJoinOrderOracle(relations, predicates)
			if len(oracle.order) != relationCount || oracle.work == 0 {
				t.Fatalf("oracle failed to produce a complete non-zero-cost plan: %+v", oracle)
			}
			plan, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("optimize generated graph: %v", err)
			}
			if len(plan.RelationOrder) != relationCount {
				t.Fatalf("incomplete plan: %v", plan.RelationOrder)
			}
			if plan.EstimatedWork < oracle.work {
				t.Fatalf("optimizer work %d is below exhaustive oracle %d; estimator/search semantics diverged",
					plan.EstimatedWork, oracle.work)
			}
			regret := plan.EstimatedWork - oracle.work
			repeated, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("repeat optimization: %v", err)
			}
			if repeated.EstimatedWork != plan.EstimatedWork || fmt.Sprint(repeated.RelationOrder) != fmt.Sprint(plan.RelationOrder) {
				t.Fatalf("non-deterministic result: first=%+v repeated=%+v", plan, repeated)
			}
			t.Logf("seed=%d relations=%d predicates=%d complete_orders=%d oracle_work=%d bounded_work=%d regret=%d heuristic=%t",
				seed, relationCount, len(predicates), completeOrders, oracle.work, plan.EstimatedWork, regret, plan.UsedHeuristic)
		})
	}
}
