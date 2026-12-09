package runtime

import "testing"

// exhaustiveJoinOracle runs the same subset-DP recurrence with a test-only
// per-subset budget large enough to retain every candidate in these fixtures.
// It is an oracle for frontier-retention regret, not a separate cost model.
func exhaustiveJoinOracle(relations []JoinOrderRelation, predicates []JoinOrderPredicate) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
		relations, predicates, nil, 0, nil, false, nil, 1<<20)
}

func joinFrontierOracleFixture(topology string, count int) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, count)
	for i := range relations {
		rows := uint64(700 + (i* i*193)%1700)
		relations[i] = JoinOrderRelation{
			Name: "oracle_" + string(rune('A'+i)),
			Rows: rows,
			DistinctKeys: map[string]uint64{"k": uint64(30 + (i*17)%90)},
			MaxKeyFrequency: map[string]uint64{"k": uint64(3 + i%7)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, count*count/2)
	add := func(left, right int) {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
		})
	}
	switch topology {
	case "chain":
		for i := 1; i < count; i++ { add(i-1, i) }
	case "star":
		for i := 1; i < count; i++ { add(0, i) }
	case "sparse":
		for i := 1; i < count; i++ {
			add(i-1, i)
			if i >= 2 && i%2 == 0 { add(i-2, i) }
		}
	case "dense":
		for left := 0; left < count; left++ {
			for right := left+1; right < count; right++ { add(left, right) }
		}
	}
	return relations, predicates
}

func TestJoinOrderBoundedFrontierRegretAgainstExhaustiveOracle(t *testing.T) {
	for _, topology := range []string{"chain", "star", "sparse", "dense"} {
		t.Run(topology, func(t *testing.T) {
			relations, predicates := joinFrontierOracleFixture(topology, 7)
			oracle, err := exhaustiveJoinOracle(relations, predicates)
			if err != nil { t.Fatalf("exhaustive oracle: %v", err) }
			bounded, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, 1)
			if err != nil { t.Fatalf("bounded planner: %v", err) }
			if len(oracle.RelationOrder) != len(relations) || len(bounded.RelationOrder) != len(relations) {
				t.Fatalf("incomplete plans: oracle=%v bounded=%v", oracle.RelationOrder, bounded.RelationOrder)
			}
			if bounded.EstimatedWork < oracle.EstimatedWork {
				t.Fatalf("bounded plan unexpectedly beats exhaustive oracle: bounded=%d oracle=%d", bounded.EstimatedWork, oracle.EstimatedWork)
			}
			if oracle.EstimatedWork == 0 {
				if bounded.EstimatedWork != 0 { t.Fatalf("nonzero bounded work %d against zero oracle", bounded.EstimatedWork) }
				return
			}
			regret := float64(bounded.EstimatedWork-oracle.EstimatedWork) / float64(oracle.EstimatedWork)
			if regret < 0 { t.Fatalf("negative plan regret %v", regret) }
			t.Logf("relations=%d predicates=%d oracle_work=%d bounded_work=%d regret=%.4f",
				len(relations), len(predicates), oracle.EstimatedWork, bounded.EstimatedWork, regret)
		})
	}
}

func TestJoinOrderExhaustiveOracleIsPermutationStable(t *testing.T) {
	relations, predicates := joinFrontierOracleFixture("sparse", 6)
	first, err := exhaustiveJoinOracle(relations, predicates)
	if err != nil { t.Fatal(err) }
	reversed := append([]JoinOrderPredicate(nil), predicates...)
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}
	second, err := exhaustiveJoinOracle(relations, reversed)
	if err != nil { t.Fatal(err) }
	if first.EstimatedWork != second.EstimatedWork {
		t.Fatalf("predicate permutation changed exhaustive work: %d != %d", first.EstimatedWork, second.EstimatedWork)
	}
}
