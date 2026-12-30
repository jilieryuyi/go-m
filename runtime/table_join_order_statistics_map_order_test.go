package runtime

import (
	"fmt"
	"sort"
	"testing"
)

// TestJoinOrderStatisticsMapInsertionOrderInvariance ensures that equivalent
// statistics maps produce the same Join plan regardless of insertion order.
func TestJoinOrderStatisticsMapInsertionOrderInvariance(t *testing.T) {
	const relationCount = 8
	relations := make([]JoinOrderRelation, relationCount)
	reversed := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:            fmt.Sprintf("map_order_r%d", i),
			Rows:            uint64(1200 + i*113),
			DistinctKeys:    make(map[string]uint64),
			MaxKeyFrequency: make(map[string]uint64),
		}
	}

	predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
	for left := 0; left < relationCount; left++ {
		for right := left + 1; right < relationCount; right++ {
			key := fmt.Sprintf("map_order_edge_%d_%d", left, right)
			relations[left].DistinctKeys[key] = uint64(9 + (left*17+right*5)%251)
			relations[right].DistinctKeys[key] = uint64(7 + (right*19+left*11)%223)
			relations[left].MaxKeyFrequency[key] = uint64(1 + (left*23+right*13)%97)
			relations[right].MaxKeyFrequency[key] = uint64(1 + (right*29+left*7)%89)
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right,
				LeftKey: key, RightKey: key,
			})
		}
	}

	for i, relation := range relations {
		reversed[i] = relation
		reversed[i].DistinctKeys = make(map[string]uint64, len(relation.DistinctKeys))
		reversed[i].MaxKeyFrequency = make(map[string]uint64, len(relation.MaxKeyFrequency))

		ndvKeys := make([]string, 0, len(relation.DistinctKeys))
		for key := range relation.DistinctKeys {
			ndvKeys = append(ndvKeys, key)
		}
		sort.Strings(ndvKeys)
		for j := len(ndvKeys) - 1; j >= 0; j-- {
			key := ndvKeys[j]
			reversed[i].DistinctKeys[key] = relation.DistinctKeys[key]
		}

		frequencyKeys := make([]string, 0, len(relation.MaxKeyFrequency))
		for key := range relation.MaxKeyFrequency {
			frequencyKeys = append(frequencyKeys, key)
		}
		sort.Strings(frequencyKeys)
		for j := len(frequencyKeys) - 1; j >= 0; j-- {
			key := frequencyKeys[j]
			reversed[i].MaxKeyFrequency[key] = relation.MaxKeyFrequency[key]
		}
	}

	orderNames := func(plan JoinOrderPlan, input []JoinOrderRelation) []string {
		names := make([]string, len(plan.RelationOrder))
		for i, relationIndex := range plan.RelationOrder {
			if relationIndex < 0 || relationIndex >= len(input) {
				return nil
			}
			names[i] = input[relationIndex].Name
		}
		return names
	}

	for _, capacity := range []int{0, 1, 4, 16, 32, 64, 128} {
		original, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, capacity)
		if err != nil {
			t.Fatalf("capacity %d original statistics: %v", capacity, err)
		}
		reordered, err := optimizeInnerJoinOrderWithFrontierLimit(reversed, predicates, nil, capacity)
		if err != nil {
			t.Fatalf("capacity %d reversed statistics: %v", capacity, err)
		}
		if original.EstimatedWork != reordered.EstimatedWork ||
			original.UsedHeuristic != reordered.UsedHeuristic ||
			fmt.Sprint(orderNames(original, relations)) != fmt.Sprint(orderNames(reordered, reversed)) {
			t.Fatalf("capacity %d depends on statistics-map insertion order: "+
				"original work/order/heuristic=%d/%v/%t, reordered=%d/%v/%t",
				capacity, original.EstimatedWork, orderNames(original, relations), original.UsedHeuristic,
				reordered.EstimatedWork, orderNames(reordered, reversed), reordered.UsedHeuristic)
		}
	}
}
