package runtime

import "testing"

func TestOptimizeInnerJoinOrderCompositeKeyBenchmarkFixture(t *testing.T) {
	for _, relationCount := range []int{4, 8} {
		for _, dense := range []bool{false, true} {
			relations, predicates := makeJoinOrderCompositeBenchmarkInput(relationCount, dense)
			first, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("relations=%d dense=%v: %v", relationCount, dense, err)
			}
			second, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("second run relations=%d dense=%v: %v", relationCount, dense, err)
			}
			if len(first.RelationOrder) != relationCount || len(second.RelationOrder) != relationCount {
				t.Fatalf("relations=%d dense=%v: plan lengths %d and %d",
					relationCount, dense, len(first.RelationOrder), len(second.RelationOrder))
			}
			for i := range first.RelationOrder {
				if first.RelationOrder[i] != second.RelationOrder[i] {
					t.Fatalf("relations=%d dense=%v: nondeterministic order at %d: %v vs %v",
						relationCount, dense, i, first.RelationOrder, second.RelationOrder)
				}
			}
		}
	}
}
