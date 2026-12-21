package runtime

import (
	"fmt"
	"testing"
)

// TestOptimizeInnerJoinOrderGeneratedAgainstExhaustiveOracle generates small
// connected graph topologies with deterministic statistics and compares the
// bounded DP against an independently enumerated complete-order oracle.
// Keeping relation counts at six or below makes exhaustive enumeration cheap
// while varying graph density, cardinalities, NDVs, and residual selectivity. The expanded campaign includes seven-relation cases.
func TestOptimizeInnerJoinOrderGeneratedAgainstExhaustiveOracle(t *testing.T) {
	next := func(state *uint64) uint64 {
		*state = *state*6364136223846793005 + 1442695040888963407
		return *state
	}

	for seed := uint64(1); seed <= 96; seed++ {
		t.Run(fmt.Sprintf("seed_%02d", seed), func(t *testing.T) {
			rng := seed
			relationCount := 3 + int(next(&rng)%5)
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				rows := uint64(80 + next(&rng)%920)
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("generated_%02d_r%02d", seed, i),
					Rows: rows,
					DistinctKeys: make(map[string]uint64),
				}
			}

			type edge struct{ left, right int }
			edges := make([]edge, 0, relationCount*(relationCount-1)/2)
			used := make(map[[2]int]bool)
			addEdge := func(left, right int) {
				if left > right { left, right = right, left }
				key := [2]int{left, right}
				if used[key] { return }
				used[key] = true
				edges = append(edges, edge{left, right})
			}
			// A random spanning tree guarantees connectivity for every seed.
			for relation := 1; relation < relationCount; relation++ {
				parent := int(next(&rng) % uint64(relation))
				addEdge(parent, relation)
			}
			// Add a deterministic random subset of remaining edges.
			for left := 0; left < relationCount; left++ {
				for right := left + 1; right < relationCount; right++ {
					if next(&rng)%100 < 38 {
						addEdge(left, right)
					}
				}
			}

			predicates := make([]JoinOrderPredicate, 0, len(edges))
			for edgeIndex, edge := range edges {
				key := fmt.Sprintf("edge_%02d", edgeIndex)
				leftRows := relations[edge.left].Rows
				rightRows := relations[edge.right].Rows
				relations[edge.left].DistinctKeys[key] = 1 + next(&rng)%leftRows
				relations[edge.right].DistinctKeys[key] = 1 + next(&rng)%rightRows
				predicate := JoinOrderPredicate{
					LeftRelation: edge.left, RightRelation: edge.right,
					LeftKey: key, RightKey: key,
				}
				// Include valid rational residual estimates on a subset of
				// edges, including selectivity zero. Draw the denominator
				// first so the numerator can never exceed it.
				if next(&rng)%4 == 0 {
					predicate.ResidualSelectivityDenominator = 1 + next(&rng)%5
					predicate.ResidualSelectivityNumerator = next(&rng) % (predicate.ResidualSelectivityDenominator + 1)
				}
				predicates = append(predicates, predicate)
			}

			assertJoinOrderMatchesOracle(t, relations, predicates)
		})
	}
}
