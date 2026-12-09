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


// TestJoinOrderFrontierRegretBudgetMatrix records how plan quality changes
// across explicit capacity levels. The matrix intentionally logs measurements
// instead of imposing a universal regret threshold across graph topologies.
func TestJoinOrderFrontierRegretBudgetMatrix(t *testing.T) {
	cases := []struct {
		topology string
		count int
	}{
		{"chain", 8}, {"star", 8}, {"sparse", 8}, {"dense", 8},
		{"chain", 10}, {"star", 10}, {"sparse", 10},
	}
	for _, tc := range cases {
		t.Run(tc.topology+"/relations_"+string(rune('0'+tc.count/10))+string(rune('0'+tc.count%10)), func(t *testing.T) {
			relations, predicates := joinFrontierOracleFixture(tc.topology, tc.count)
			oracle, err := exhaustiveJoinOracle(relations, predicates)
			if err != nil { t.Fatalf("oracle: %v", err) }
			for _, budget := range []int{1, 4, 16, 64} {
				plan, planErr := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, budget)
				if planErr != nil { t.Fatalf("budget %d: %v", budget, planErr) }
				if len(plan.RelationOrder) != tc.count {
					t.Fatalf("budget %d returned incomplete order %v", budget, plan.RelationOrder)
				}
				if plan.EstimatedWork < oracle.EstimatedWork {
					t.Fatalf("budget %d beats exhaustive reference: bounded=%d oracle=%d",
						budget, plan.EstimatedWork, oracle.EstimatedWork)
				}
				regret := float64(0)
				if oracle.EstimatedWork > 0 {
					regret = float64(plan.EstimatedWork-oracle.EstimatedWork) / float64(oracle.EstimatedWork)
				}
				t.Logf("topology=%s relations=%d budget=%d oracle=%d bounded=%d regret=%.6f",
					tc.topology, tc.count, budget, oracle.EstimatedWork, plan.EstimatedWork, regret)
			}
		})
	}
}

// BenchmarkJoinOrderFrontierTopologyScales measures planner CPU and
// allocations for all supported fixture graph families at 8/10/12 relations.
func BenchmarkJoinOrderFrontierTopologyScales(b *testing.B) {
	for _, topology := range []string{"chain", "star", "sparse", "dense"} {
		for _, count := range []int{8, 10, 12} {
			b.Run(topology+"/relations_"+string(rune('0'+count/10))+string(rune('0'+count%10)), func(b *testing.B) {
				relations, predicates := joinFrontierOracleFixture(topology, count)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := OptimizeInnerJoinOrder(relations, predicates); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}


// TestJoinOrderFrontierRegretAcrossStatisticsConfidence compares the same
// graph under incomplete distribution metadata and complete exact histograms.
// This separates capacity effects from the additional state carried by exact
// key-frequency evidence.
func TestJoinOrderFrontierRegretAcrossStatisticsConfidence(t *testing.T) {
	for _, topology := range []string{"star", "sparse", "dense"} {
		t.Run(topology, func(t *testing.T) {
			partialRelations, predicates := joinFrontierOracleFixture(topology, 8)
			exactRelations := append([]JoinOrderRelation(nil), partialRelations...)
			for i := range exactRelations {
				rows := exactRelations[i].Rows
				left := rows / 2
				right := rows - left
				exactRelations[i].DistinctKeys = map[string]uint64{"k": 2}
				maxFrequency := left
				if right > maxFrequency { maxFrequency = right }
				exactRelations[i].MaxKeyFrequency = map[string]uint64{"k": maxFrequency}
				exactRelations[i].KeyFrequencyByValue = map[string]map[string]uint64{
					"k": {"left": left, "right": right},
				}
			}
			for _, scenario := range []struct {
				name string
				relations []JoinOrderRelation
			}{
				{"partial", partialRelations},
				{"exact", exactRelations},
			} {
				oracle, err := exhaustiveJoinOracle(scenario.relations, predicates)
				if err != nil { t.Fatalf("%s oracle: %v", scenario.name, err) }
				bounded, err := optimizeInnerJoinOrderWithFrontierLimit(scenario.relations, predicates, nil, 4)
				if err != nil { t.Fatalf("%s bounded planner: %v", scenario.name, err) }
				if len(oracle.RelationOrder) != len(scenario.relations) ||
					len(bounded.RelationOrder) != len(scenario.relations) {
					t.Fatalf("%s produced incomplete plan: oracle=%v bounded=%v",
						scenario.name, oracle.RelationOrder, bounded.RelationOrder)
				}
				if bounded.EstimatedWork < oracle.EstimatedWork {
					t.Fatalf("%s bounded work %d is below oracle %d",
						scenario.name, bounded.EstimatedWork, oracle.EstimatedWork)
				}
				t.Logf("topology=%s statistics=%s oracle=%d bounded=%d",
					topology, scenario.name, oracle.EstimatedWork, bounded.EstimatedWork)
			}
		})
	}
}

func BenchmarkJoinOrderFrontierBudgetSensitivity(b *testing.B) {
	relations, predicates := joinFrontierOracleFixture("sparse", 10)
	for _, budget := range []int{1, 4, 16, 64, 128} {
		b.Run("frontier_"+string(rune('0'+budget/100))+string(rune('0'+(budget/10)%10))+string(rune('0'+budget%10)), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, budget); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


// exactStarJoinOracle is deliberately independent of the production DP.
// For complete single-key frequency maps, every intermediate bucket is the
// product of its input bucket counts. It enumerates legal left-deep orders
// and evaluates the documented work recurrence directly.
func exactStarJoinOracle(relations []JoinOrderRelation, center int) (uint64, []int) {
	used := make([]bool, len(relations))
	order := make([]int, 0, len(relations))
	var bestWork uint64 = ^uint64(0)
	var bestOrder []int
	var visit func()
	visit = func() {
		if len(order) == len(relations) {
			buckets := make(map[string]uint64)
			for value, count := range relations[order[0]].KeyFrequencyByValue["k"] {
				buckets[value] = count
			}
			rows := relations[order[0]].Rows
			var work uint64
			for _, relationIndex := range order[1:] {
				next := make(map[string]uint64)
				var nextRows uint64
				for value, leftCount := range buckets {
					if rightCount := relations[relationIndex].KeyFrequencyByValue["k"][value]; rightCount > 0 {
						count := leftCount * rightCount
						next[value] = count
						nextRows += count
					}
				}
				work += rows*relations[relationIndex].Rows + nextRows
				rows, buckets = nextRows, next
			}
			if work < bestWork {
				bestWork = work
				bestOrder = append(bestOrder[:0], order...)
			}
			return
		}
		for candidate := range relations {
			if used[candidate] { continue }
			if len(order) == 0 {
				// Every legal two-relation seed in a star contains its center.
			} else if len(order) == 1 {
				if order[0] != center && candidate != center { continue }
			} else if order[0] != center && order[1] != center {
				continue
			}
			used[candidate] = true
			order = append(order, candidate)
			visit()
			order = order[:len(order)-1]
			used[candidate] = false
		}
	}
	visit()
	return bestWork, bestOrder
}

func exactStarJoinFixture(count int) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, count)
	for i := range relations {
		left := uint64(2 + (i*7)%5)
		right := uint64(3 + (i*11)%7)
		rows := left + right
		relations[i] = JoinOrderRelation{
			Name: "exact_star_" + string(rune('A'+i)),
			Rows: rows,
			DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{
				"k": {"left": left, "right": right},
			},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, count-1)
	for i := 1; i < count; i++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: 0, RightRelation: i, LeftKey: "k", RightKey: "k",
		})
	}
	return relations, predicates
}

func TestJoinOrderMatchesIndependentExactStarEnumeration(t *testing.T) {
	for _, count := range []int{4, 5, 6, 7, 8} {
		t.Run("relations_"+string(rune('0'+count/10))+string(rune('0'+count%10)), func(t *testing.T) {
			relations, predicates := exactStarJoinFixture(count)
			oracleWork, oracleOrder := exactStarJoinOracle(relations, 0)
			plan, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
				relations, predicates, nil, 0, nil, false, nil, 1<<20)
			if err != nil { t.Fatal(err) }
			if plan.EstimatedWork != oracleWork {
				t.Fatalf("independent oracle mismatch: planner=%d oracle=%d planner_order=%v oracle_order=%v",
					plan.EstimatedWork, oracleWork, plan.RelationOrder, oracleOrder)
			}
			if len(plan.RelationOrder) != count || len(oracleOrder) != count {
				t.Fatalf("incomplete result: planner=%v oracle=%v", plan.RelationOrder, oracleOrder)
			}

			reversed := append([]JoinOrderPredicate(nil), predicates...)
			for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
				reversed[left], reversed[right] = reversed[right], reversed[left]
			}
			permuted, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
				relations, reversed, nil, 0, nil, false, nil, 1<<20)
			if err != nil { t.Fatal(err) }
			if permuted.EstimatedWork != oracleWork {
				t.Fatalf("predicate permutation diverged from independent oracle: planner=%d oracle=%d",
					permuted.EstimatedWork, oracleWork)
			}
		})
	}
}


// exactStarJoinFixtureWithSeed varies complete frequency distributions while
// preserving a connected star graph. All arithmetic remains small enough for
// exact uint64 evaluation, making it suitable for a factorial reference search.
func exactStarJoinFixtureWithSeed(count, seed int) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, count)
	for i := range relations {
		buckets := make(map[string]uint64, 3)
		var rows uint64
		for bucket := 0; bucket < 3; bucket++ {
			frequency := uint64(1 + (seed*13+i*7+bucket*11)%17)
			buckets[string(rune('a'+bucket))] = frequency
			rows += frequency
		}
		maxFrequency := uint64(0)
		for _, frequency := range buckets {
			if frequency > maxFrequency { maxFrequency = frequency }
		}
		relations[i] = JoinOrderRelation{
			Name: "seeded_star_" + string(rune('A'+i)),
			Rows: rows,
			DistinctKeys: map[string]uint64{"k": 3},
			MaxKeyFrequency: map[string]uint64{"k": maxFrequency},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": buckets},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, count-1)
	for i := 1; i < count; i++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: 0, RightRelation: i, LeftKey: "k", RightKey: "k",
		})
	}
	return relations, predicates
}

func TestJoinOrderIndependentOracleAcrossExactFrequencySeeds(t *testing.T) {
	for _, count := range []int{5, 6, 7} {
		for seed := 0; seed < 12; seed++ {
			t.Run("n"+string(rune('0'+count))+"_seed"+string(rune('0'+seed/10))+string(rune('0'+seed%10)), func(t *testing.T) {
				relations, predicates := exactStarJoinFixtureWithSeed(count, seed)
				oracleWork, oracleOrder := exactStarJoinOracle(relations, 0)
				for _, budget := range []int{1, 4, 16, 1 << 20} {
					plan, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
						relations, predicates, nil, 0, nil, false, nil, budget)
					if err != nil { t.Fatalf("budget=%d: %v", budget, err) }
					if len(plan.RelationOrder) != count {
						t.Fatalf("budget=%d incomplete plan=%v", budget, plan.RelationOrder)
					}
					if plan.EstimatedWork < oracleWork {
						t.Fatalf("budget=%d planner work=%d below independent optimum=%d order=%v oracle_order=%v",
							budget, plan.EstimatedWork, oracleWork, plan.RelationOrder, oracleOrder)
					}
					if budget == 1<<20 && plan.EstimatedWork != oracleWork {
						t.Fatalf("unbounded planner differs from independent optimum: planner=%d oracle=%d order=%v oracle_order=%v",
							plan.EstimatedWork, oracleWork, plan.RelationOrder, oracleOrder)
					}
				}
			})
		}
	}
}


// exactConnectedTreeJoinOracle enumerates every connected left-deep order for
// a tree-shaped equality graph. A connected prefix has exactly one edge to
// each newly admitted node, so the shared-key bucket recurrence is exact.
func exactConnectedTreeJoinOracle(relations []JoinOrderRelation, predicates []JoinOrderPredicate) (uint64, []int) {
	adjacent := make([][]bool, len(relations))
	for i := range adjacent {
		adjacent[i] = make([]bool, len(relations))
	}
	for _, predicate := range predicates {
		adjacent[predicate.LeftRelation][predicate.RightRelation] = true
		adjacent[predicate.RightRelation][predicate.LeftRelation] = true
	}

	used := make([]bool, len(relations))
	order := make([]int, 0, len(relations))
	bestWork := ^uint64(0)
	var bestOrder []int
	var visit func(uint64, uint64, map[string]uint64)
	visit = func(work, rows uint64, buckets map[string]uint64) {
		if len(order) == len(relations) {
			if work < bestWork {
				bestWork = work
				bestOrder = append([]int(nil), order...)
			}
			return
		}
		for candidate := range relations {
			if used[candidate] {
				continue
			}
			connected := len(order) == 0
			for _, joined := range order {
				if adjacent[candidate][joined] {
					connected = true
					break
				}
			}
			if !connected {
				continue
			}

			next := make(map[string]uint64)
			var nextRows uint64
			if len(order) == 0 {
				for value, count := range relations[candidate].KeyFrequencyByValue["k"] {
					next[value] = count
					nextRows += count
				}
			} else {
				for value, leftCount := range buckets {
					if rightCount := relations[candidate].KeyFrequencyByValue["k"][value]; rightCount > 0 {
						count := leftCount * rightCount
						next[value] = count
						nextRows += count
					}
				}
			}

			nextWork := work
			if len(order) > 0 {
				nextWork += rows*relations[candidate].Rows + nextRows
			}
			used[candidate] = true
			order = append(order, candidate)
			visit(nextWork, nextRows, next)
			order = order[:len(order)-1]
			used[candidate] = false
		}
	}
	visit(0, 0, nil)
	return bestWork, bestOrder
}

func exactTreeJoinFixture(topology string, count, seed int) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, count)
	for i := range relations {
		buckets := make(map[string]uint64, 3)
		var rows, maxFrequency uint64
		for bucket := 0; bucket < 3; bucket++ {
			frequency := uint64(1 + (seed*13+i*7+bucket*11)%5)
			buckets[string(rune('a'+bucket))] = frequency
			rows += frequency
			if frequency > maxFrequency {
				maxFrequency = frequency
			}
		}
		relations[i] = JoinOrderRelation{
			Name: "tree_" + string(rune('A'+i)),
			Rows: rows,
			DistinctKeys: map[string]uint64{"k": 3},
			MaxKeyFrequency: map[string]uint64{"k": maxFrequency},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": buckets},
		}
	}

	predicates := make([]JoinOrderPredicate, 0, count-1)
	add := func(left, right int) {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
		})
	}
	switch topology {
	case "chain":
		for i := 1; i < count; i++ {
			add(i-1, i)
		}
	case "star":
		for i := 1; i < count; i++ {
			add(0, i)
		}
	case "balanced":
		for i := 1; i < count; i++ {
			add((i-1)/2, i)
		}
	default:
		panic("unknown tree topology: " + topology)
	}
	return relations, predicates
}

// TestJoinOrderIndependentOracleAcrossTreeTopologies checks exact cardinality
// propagation and connected-order enumeration across three distinct tree
// shapes, deterministic skew distributions, and multiple frontier budgets.
func TestJoinOrderIndependentOracleAcrossTreeTopologies(t *testing.T) {
	for _, topology := range []string{"chain", "star", "balanced"} {
		for _, count := range []int{4, 5, 6, 7, 8} {
			for seed := 0; seed < 4; seed++ {
				name := topology + "/n" + string(rune('0'+count)) + "/seed" + string(rune('0'+seed))
				t.Run(name, func(t *testing.T) {
					relations, predicates := exactTreeJoinFixture(topology, count, seed)
					oracleWork, oracleOrder := exactConnectedTreeJoinOracle(relations, predicates)
					for _, budget := range []int{1, 4, 16, 1 << 20} {
						plan, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
							relations, predicates, nil, 0, nil, false, nil, budget)
						if err != nil {
							t.Fatalf("budget=%d: %v", budget, err)
						}
						if len(plan.RelationOrder) != count {
							t.Fatalf("budget=%d incomplete plan=%v", budget, plan.RelationOrder)
						}
						if plan.EstimatedWork < oracleWork {
							t.Fatalf("budget=%d planner work=%d below independent optimum=%d planner_order=%v oracle_order=%v",
								budget, plan.EstimatedWork, oracleWork, plan.RelationOrder, oracleOrder)
						}
						if budget == 1<<20 && plan.EstimatedWork != oracleWork {
							t.Fatalf("unbounded planner differs from independent optimum: planner=%d oracle=%d planner_order=%v oracle_order=%v",
								plan.EstimatedWork, oracleWork, plan.RelationOrder, oracleOrder)
						}
					}
				})
			}
		}
	}
}


// TestJoinOrderExactFrequencyValidationRejectsIncompleteAndOverflowingStats
// protects the boundary between exact cardinality evidence and heuristic
// fallback. Invalid distributions must never be accepted as exact inputs.
func TestJoinOrderExactFrequencyValidationRejectsIncompleteAndOverflowingStats(t *testing.T) {
	tests := []struct {
		name string
		buckets map[string]uint64
		rows uint64
		want bool
	}{
		{"complete", map[string]uint64{"a": 3, "b": 2}, 5, true},
		{"empty_relation", map[string]uint64{}, 0, true},
		{"missing_rows", map[string]uint64{"a": 3}, 5, false},
		{"extra_rows", map[string]uint64{"a": 6}, 5, false},
		{"zero_bucket", map[string]uint64{"a": 5, "b": 0}, 5, false},
		{"empty_nonempty_relation", map[string]uint64{}, 5, false},
		{"sum_overflow", map[string]uint64{"a": ^uint64(0), "b": 1}, ^uint64(0), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := completeJoinValueFrequencyMap(tc.buckets, tc.rows); got != tc.want {
				t.Fatalf("completeJoinValueFrequencyMap(%v, %d)=%v, want %v",
					tc.buckets, tc.rows, got, tc.want)
			}
		})
	}
}

func TestJoinOrderExactFrequencyJoinOverflowAndResidualBounds(t *testing.T) {
	if rows, distribution, ok := joinOrderExactFrequencyJoin(
		map[string]uint64{"x": ^uint64(0)}, ^uint64(0),
		map[string]uint64{"x": 2}, 2,
	); ok || rows != 0 || distribution != nil {
		t.Fatalf("overflowing exact join accepted: rows=%d distribution=%v ok=%v", rows, distribution, ok)
	}

	raw := map[string]uint64{"a": 6, "b": 4}
	if rows, filtered, ok := joinOrderApplyExactResidualDistribution(raw, map[string]uint64{"a": 3, "b": 2}); !ok || rows != 5 || len(filtered) != 2 {
		t.Fatalf("valid residual distribution rejected: rows=%d filtered=%v ok=%v", rows, filtered, ok)
	}
	for _, invalid := range []map[string]uint64{
		{"a": 7},             // exceeds the raw bucket
		{"missing": 1},       // introduces an impossible key
		{"a": 1, "b": 0},     // zero buckets are not evidence
	} {
		if rows, filtered, ok := joinOrderApplyExactResidualDistribution(raw, invalid); ok || rows != 0 || filtered != nil {
			t.Fatalf("invalid residual distribution accepted: input=%v rows=%d filtered=%v", invalid, rows, filtered)
		}
	}
}

// TestJoinOrderCyclicGraphProducesStableConnectedPlans exercises cyclic
// equality graphs separately from the tree-only exact oracle. Multiple
// predicates may constrain one transition, so this test checks legal,
// deterministic planning without asserting the tree oracle's recurrence.
func TestJoinOrderCyclicGraphProducesStableConnectedPlans(t *testing.T) {
	relations, predicates := exactTreeJoinFixture("chain", 7, 2)
	predicates = append(predicates,
		JoinOrderPredicate{LeftRelation: 0, RightRelation: 2, LeftKey: "k", RightKey: "k"},
		JoinOrderPredicate{LeftRelation: 2, RightRelation: 5, LeftKey: "k", RightKey: "k"},
		JoinOrderPredicate{LeftRelation: 0, RightRelation: 6, LeftKey: "k", RightKey: "k"},
	)
	first, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
		relations, predicates, nil, 0, nil, false, nil, 1<<20)
	if err != nil {
		t.Fatalf("cyclic graph planning: %v", err)
	}
	if len(first.RelationOrder) != len(relations) {
		t.Fatalf("cyclic graph returned incomplete order: %v", first.RelationOrder)
	}
	reversed := append([]JoinOrderPredicate(nil), predicates...)
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}
	second, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
		relations, reversed, nil, 0, nil, false, nil, 1<<20)
	if err != nil {
		t.Fatalf("reversed cyclic graph planning: %v", err)
	}
	if len(second.RelationOrder) != len(relations) || first.EstimatedWork != second.EstimatedWork {
		t.Fatalf("predicate order changed cyclic plan quality: first=%d/%v second=%d/%v",
			first.EstimatedWork, first.RelationOrder, second.EstimatedWork, second.RelationOrder)
	}
}
