package runtime

import (
	"fmt"
	"math"
	"math/big"
	"testing"
)

// TestOptimizeInnerJoinOrderRegretMatrix measures bounded-search quality
// against the independent exhaustive oracle across graph shapes. It deliberately
// records regret instead of requiring zero regret: a bounded frontier is a
// heuristic, and the test must expose rather than conceal that trade-off.
func TestOptimizeInnerJoinOrderRegretMatrix(t *testing.T) {
	type edge struct{ left, right int }
	fixtures := []struct {
		name string
		edges []edge
	}{
		{name: "chain", edges: []edge{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}}},
		{name: "star", edges: []edge{{0, 1}, {0, 2}, {0, 3}, {0, 4}, {0, 5}}},
		{name: "cycle", edges: []edge{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}, {5, 0}}},
		{name: "dense", edges: []edge{
			{0, 1}, {0, 2}, {0, 3}, {0, 4}, {0, 5},
			{1, 2}, {1, 3}, {1, 4}, {1, 5},
			{2, 3}, {2, 4}, {2, 5}, {3, 4}, {3, 5}, {4, 5},
		}},
	}
	const relationCount = 6
	for fixtureIndex, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("r%d", i),
					Rows: uint64(500 + ((i*193 + fixtureIndex*71) % 1100)),
					DistinctKeys: make(map[string]uint64),
				}
			}
			predicates := make([]JoinOrderPredicate, 0, len(fixture.edges))
			for edgeIndex, e := range fixture.edges {
				key := fmt.Sprintf("e%d", edgeIndex)
				relations[e.left].DistinctKeys[key] = uint64(11 + (edgeIndex*17+e.left*7)%97)
				relations[e.right].DistinctKeys[key] = uint64(13 + (edgeIndex*23+e.right*5)%89)
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: e.left, RightRelation: e.right,
					LeftKey: key, RightKey: key,
				})
			}

			oracle, completeOrders, visitedPrefixes, legalTransitions :=
				exhaustiveJoinOrderOracle(relations, predicates)
			if oracle.work == math.MaxUint64 {
				t.Fatal("exhaustive oracle found no complete legal order")
			}
			bounded, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("bounded optimizer: %v", err)
			}
			if bounded.EstimatedWork < oracle.work {
				t.Fatalf("bounded work %d is below oracle work %d; estimator models diverged",
					bounded.EstimatedWork, oracle.work)
			}

			regret := bounded.EstimatedWork - oracle.work
			regretBasisPoints := uint64(0)
			if oracle.work > 0 {
				scaled := new(big.Int).Mul(new(big.Int).SetUint64(regret), big.NewInt(10000))
				scaled.Quo(scaled, new(big.Int).SetUint64(oracle.work))
				if scaled.IsUint64() {
					regretBasisPoints = scaled.Uint64()
				} else {
					regretBasisPoints = math.MaxUint64
				}
			}
			t.Logf("shape=%s complete_orders=%d visited_prefixes=%d legal_transitions=%d oracle_work=%d bounded_work=%d regret=%d regret_basis_points=%d bounded_order=%v oracle_order=%v",
				fixture.name, completeOrders, visitedPrefixes, legalTransitions,
				oracle.work, bounded.EstimatedWork, regret, regretBasisPoints,
				bounded.RelationOrder, oracle.order)
			if len(bounded.RelationOrder) != relationCount {
				t.Fatalf("incomplete bounded order: got %d relations, want %d",
					len(bounded.RelationOrder), relationCount)
			}
		})
	}
}
