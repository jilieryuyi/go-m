package runtime

import "testing"

// exhaustiveJoinOracle runs the same subset-DP recurrence with a test-only
// per-subset budget large enough to retain every candidate in these fixtures.
// It is an oracle for frontier-retention regret, not a separate cost model.
func exhaustiveJoinOracle(relations []JoinOrderRelation, predicates []JoinOrderPredicate) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
		relations, predicates, nil, 0, nil, false, nil, 1<<12)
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

// Ten-relation fixtures are intentionally exercised only with the bounded
// production planner. The exhaustive oracle retains every per-subset candidate
// and grows combinatorially on sparse graphs at this size; using it here turns
// a frontier-budget regression test into an unbounded search stress test.
func TestJoinOrderFrontierBoundedTenRelationSparseCompletes(t *testing.T) {
	relations, predicates := joinFrontierOracleFixture("sparse", 10)
	for _, budget := range []int{1, 4, 16, 64} {
		name := "frontier_" + string(rune('0'+budget/100)) +
			string(rune('0'+(budget/10)%10)) + string(rune('0'+budget%10))
		t.Run(name, func(t *testing.T) {
			plan, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, budget)
			if err != nil {
				t.Fatalf("bounded planner with frontier budget %d: %v", budget, err)
			}
			if len(plan.RelationOrder) != len(relations) {
				t.Fatalf("frontier budget %d returned incomplete order %v", budget, plan.RelationOrder)
			}
			seen := make([]bool, len(relations))
			for _, relation := range plan.RelationOrder {
				if relation < 0 || relation >= len(seen) || seen[relation] {
					t.Fatalf("frontier budget %d returned invalid relation order %v", budget, plan.RelationOrder)
				}
				seen[relation] = true
			}
		})
	}
}

// BenchmarkJoinOrderFrontierTopologyScales measures planner CPU and
// allocations for all supported fixture graph families at 6/8/10 relations.
func BenchmarkJoinOrderFrontierTopologyScales(b *testing.B) {
	for _, topology := range []string{"chain", "star", "sparse", "dense"} {
		for _, count := range []int{6, 8, 10} {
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
	for _, count := range []int{4, 5, 6, 7} {
		t.Run("relations_"+string(rune('0'+count/10))+string(rune('0'+count%10)), func(t *testing.T) {
			relations, predicates := exactStarJoinFixture(count)
			oracleWork, oracleOrder := exactStarJoinOracle(relations, 0)
			plan, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
				relations, predicates, nil, 0, nil, false, nil, 1<<12)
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
				relations, reversed, nil, 0, nil, false, nil, 1<<12)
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
				for _, budget := range []int{1, 4, 16, 1 << 12} {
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
					if budget == 1<<12 && plan.EstimatedWork != oracleWork {
						t.Fatalf("unbounded planner differs from independent optimum: planner=%d oracle=%d order=%v oracle_order=%v",
							plan.EstimatedWork, oracleWork, plan.RelationOrder, oracleOrder)
					}
				}
			})
		}
	}
}


// exactSharedKeyGraphJoinOracle independently enumerates connected left-deep
// orders for graphs whose predicates all equate the same logical key. Cycles
// add redundant equality edges, so the shared-key bucket recurrence remains exact.
func exactSharedKeyGraphJoinOracle(relations []JoinOrderRelation, predicates []JoinOrderPredicate) (uint64, []int) {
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
		for _, count := range []int{4, 5, 6, 7} {
			for seed := 0; seed < 4; seed++ {
				name := topology + "/n" + string(rune('0'+count)) + "/seed" + string(rune('0'+seed))
				t.Run(name, func(t *testing.T) {
					relations, predicates := exactTreeJoinFixture(topology, count, seed)
					oracleWork, oracleOrder := exactSharedKeyGraphJoinOracle(relations, predicates)
					for _, budget := range []int{1, 4, 16, 1 << 12} {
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
						if budget == 1<<12 && plan.EstimatedWork != oracleWork {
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
		relations, predicates, nil, 0, nil, false, nil, 1<<12)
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
		relations, reversed, nil, 0, nil, false, nil, 1<<12)
	if err != nil {
		t.Fatalf("reversed cyclic graph planning: %v", err)
	}
	if len(second.RelationOrder) != len(relations) || first.EstimatedWork != second.EstimatedWork {
		t.Fatalf("predicate order changed cyclic plan quality: first=%d/%v second=%d/%v",
			first.EstimatedWork, first.RelationOrder, second.EstimatedWork, second.RelationOrder)
	}
}


func cloneJoinOrderRelationsForTest(relations []JoinOrderRelation) []JoinOrderRelation {
	cloned := make([]JoinOrderRelation, len(relations))
	for i, relation := range relations {
		cloned[i] = relation
		cloned[i].DistinctKeys = make(map[string]uint64, len(relation.DistinctKeys))
		for key, value := range relation.DistinctKeys { cloned[i].DistinctKeys[key] = value }
		cloned[i].MaxKeyFrequency = make(map[string]uint64, len(relation.MaxKeyFrequency))
		for key, value := range relation.MaxKeyFrequency { cloned[i].MaxKeyFrequency[key] = value }
		cloned[i].KeyFrequencyHistogram = make(map[string][]uint64, len(relation.KeyFrequencyHistogram))
		for key, values := range relation.KeyFrequencyHistogram {
			cloned[i].KeyFrequencyHistogram[key] = append([]uint64(nil), values...)
		}
		cloned[i].KeyFrequencyByValue = make(map[string]map[string]uint64, len(relation.KeyFrequencyByValue))
		for key, values := range relation.KeyFrequencyByValue {
			copyValues := make(map[string]uint64, len(values))
			for value, count := range values { copyValues[value] = count }
			cloned[i].KeyFrequencyByValue[key] = copyValues
		}
	}
	return cloned
}

// TestJoinOrderDegradedStatisticsRemainSafeAndDeterministic perturbs the
// optimizer's evidence in independent ways: incomplete exact maps, stale NDV,
// underestimated skew bounds, and reordered histograms. The test deliberately
// checks plan validity/stability, not estimated cost against the true oracle,
// because the supplied metadata is no longer exact.
func TestJoinOrderDegradedStatisticsRemainSafeAndDeterministic(t *testing.T) {
	baseRelations, predicates := exactTreeJoinFixture("chain", 7, 3)
	variants := []struct {
		name string
		mutate func([]JoinOrderRelation)
	}{
		{
			name: "incomplete_exact_buckets",
			mutate: func(relations []JoinOrderRelation) {
				buckets := relations[3].KeyFrequencyByValue["k"]
				buckets["a"]--
			},
		},
		{
			name: "stale_ndv",
			mutate: func(relations []JoinOrderRelation) {
				for i := range relations { relations[i].DistinctKeys["k"] = uint64(1 + i%2) }
			},
		},
		{
			name: "underestimated_max_frequency",
			mutate: func(relations []JoinOrderRelation) {
				for i := range relations { relations[i].MaxKeyFrequency["k"] = 1 }
			},
		},
		{
			name: "reordered_histogram",
			mutate: func(relations []JoinOrderRelation) {
				for i := range relations {
					buckets := relations[i].KeyFrequencyByValue["k"]
					histogram := make([]uint64, 0, len(buckets))
					for _, frequency := range buckets { histogram = append(histogram, frequency) }
					for left, right := 0, len(histogram)-1; left < right; left, right = left+1, right-1 {
						histogram[left], histogram[right] = histogram[right], histogram[left]
					}
					relations[i].KeyFrequencyHistogram = map[string][]uint64{"k": histogram}
				}
			},
		},
		{
			name: "mixed_stale_statistics",
			mutate: func(relations []JoinOrderRelation) {
				for i := range relations {
					relations[i].DistinctKeys["k"] = uint64(1 + (i*3)%3)
					relations[i].MaxKeyFrequency["k"] = uint64(1 + i%2)
					if i%2 == 0 { delete(relations[i].KeyFrequencyByValue, "k") }
				}
			},
		},
	}
	for _, variant := range variants {
		t.Run(variant.name, func(t *testing.T) {
			relations := cloneJoinOrderRelationsForTest(baseRelations)
			variant.mutate(relations)
			first, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
				relations, predicates, nil, 0, nil, false, nil, 1<<12)
			if err != nil { t.Fatalf("first plan: %v", err) }
			if len(first.RelationOrder) != len(relations) {
				t.Fatalf("incomplete plan: %v", first.RelationOrder)
			}
			seen := make(map[int]bool, len(relations))
			for _, relation := range first.RelationOrder {
				if relation < 0 || relation >= len(relations) || seen[relation] {
					t.Fatalf("invalid relation order: %v", first.RelationOrder)
				}
				seen[relation] = true
			}
			second, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
				relations, predicates, nil, 0, nil, false, nil, 1<<12)
			if err != nil { t.Fatalf("repeat plan: %v", err) }
			if first.EstimatedWork != second.EstimatedWork || !equalIntSlices(first.RelationOrder, second.RelationOrder) {
				t.Fatalf("same degraded stats produced unstable plans: first=%d/%v second=%d/%v",
					first.EstimatedWork, first.RelationOrder, second.EstimatedWork, second.RelationOrder)
			}
		})
	}
}

func equalIntSlices(left, right []int) bool {
	if len(left) != len(right) { return false }
	for i := range left { if left[i] != right[i] { return false } }
	return true
}


// TestJoinOrderCyclicRedundantEqualitiesDoNotApplyExtraSelectivity verifies
// that a cycle of transitive equalities does not shrink the result repeatedly.
// The independent enumerator applies the shared-key equality only once per
// relation, while the optimizer must recognize cycle edges as implied.
func TestJoinOrderCyclicRedundantEqualitiesDoNotApplyExtraSelectivity(t *testing.T) {
	relations, predicates := exactTreeJoinFixture("chain", 6, 1)
	predicates = append(predicates,
		JoinOrderPredicate{LeftRelation: 0, RightRelation: 2, LeftKey: "k", RightKey: "k"},
		JoinOrderPredicate{LeftRelation: 1, RightRelation: 3, LeftKey: "k", RightKey: "k"},
		JoinOrderPredicate{LeftRelation: 2, RightRelation: 5, LeftKey: "k", RightKey: "k"},
		JoinOrderPredicate{LeftRelation: 0, RightRelation: 5, LeftKey: "k", RightKey: "k"},
	)
	oracleWork, oracleOrder := exactSharedKeyGraphJoinOracle(relations, predicates)
	for _, budget := range []int{1, 8, 1 << 12} {
		plan, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
			relations, predicates, nil, 0, nil, false, nil, budget)
		if err != nil { t.Fatalf("budget=%d: %v", budget, err) }
		if len(plan.RelationOrder) != len(relations) {
			t.Fatalf("budget=%d incomplete plan: %v", budget, plan.RelationOrder)
		}
		if plan.EstimatedWork < oracleWork {
			t.Fatalf("budget=%d estimated work %d is below independent optimum %d; plan=%v oracle=%v",
				budget, plan.EstimatedWork, oracleWork, plan.RelationOrder, oracleOrder)
		}
		if budget == 1<<12 {
			if plan.EstimatedWork != oracleWork {
				t.Fatalf("cyclic equality edges were double-counted: planner=%d oracle=%d plan=%v oracle=%v",
					plan.EstimatedWork, oracleWork, plan.RelationOrder, oracleOrder)
			}
			last := len(plan.EstimatedRowsAfterStep) - 1
			if last < 0 || plan.EstimatedCardinalityIsHeuristicAfterStep[last] ||
				!plan.EstimatedJoinSkewIsExactAfterStep[last] ||
				plan.CardinalityEvidenceAfterStep[last] != JoinCardinalityEvidenceExact {
				t.Fatalf("redundant cycle edges degraded exact evidence: heuristic=%v skew_exact=%v evidence=%v",
					plan.EstimatedCardinalityIsHeuristicAfterStep, plan.EstimatedJoinSkewIsExactAfterStep,
					plan.CardinalityEvidenceAfterStep)
			}
		}
	}
}

// TestJoinOrderCompositeKeyExactFrequencyPropagation checks exact frequency
// matching for a composite equality key, including reversed input orientation.
func TestJoinOrderCompositeKeyExactFrequencyPropagation(t *testing.T) {
	leftBuckets := map[string]uint64{"north\x1fretail": 3, "south\x1fwholesale": 2}
	rightBuckets := map[string]uint64{"north\x1fretail": 4, "south\x1fwholesale": 5}
	makeRelation := func(name string, buckets map[string]uint64) JoinOrderRelation {
		var rows, maxFrequency uint64
		for _, frequency := range buckets {
			rows += frequency
			if frequency > maxFrequency { maxFrequency = frequency }
		}
		return JoinOrderRelation{
			Name: name, Rows: rows,
			DistinctKeys: map[string]uint64{"region\x1fchannel": uint64(len(buckets))},
			MaxKeyFrequency: map[string]uint64{"region\x1fchannel": maxFrequency},
			KeyFrequencyByValue: map[string]map[string]uint64{"region\x1fchannel": buckets},
		}
	}
	left := makeRelation("left", leftBuckets)
	right := makeRelation("right", rightBuckets)
	cases := []struct {
		name string
		relations []JoinOrderRelation
		predicate JoinOrderPredicate
	}{
		{
			name: "left_to_right",
			relations: []JoinOrderRelation{left, right},
			predicate: JoinOrderPredicate{LeftRelation: 0, RightRelation: 1, LeftKeys: []string{"region", "channel"}, RightKeys: []string{"region", "channel"}},
		},
		{
			name: "right_to_left",
			relations: []JoinOrderRelation{right, left},
			predicate: JoinOrderPredicate{LeftRelation: 1, RightRelation: 0, LeftKeys: []string{"region", "channel"}, RightKeys: []string{"region", "channel"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := OptimizeInnerJoinOrder(tc.relations, []JoinOrderPredicate{tc.predicate})
			if err != nil { t.Fatal(err) }
			if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 22 {
				t.Fatalf("composite exact join rows=%v, want [22]", plan.EstimatedRowsAfterStep)
			}
			if len(plan.EstimatedJoinSkewIsExactAfterStep) != 1 || !plan.EstimatedJoinSkewIsExactAfterStep[0] {
				t.Fatalf("composite exact distribution lost confidence: %+v", plan.EstimatedJoinSkewIsExactAfterStep)
			}
		})
	}
}


// TestJoinOrderRedundantEqualityClosureDistinguishesIndependentKeys exercises
// the equality closure with multiple logical columns. An implied equality on
// column a must not erase a new equality on column b, including when both are
// packaged into one composite predicate.
func TestJoinOrderRedundantEqualityClosureDistinguishesIndependentKeys(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "a"},
		{LeftRelation: 2, RightRelation: 0, LeftKey: "a", RightKey: "a"},
		{LeftRelation: 2, RightRelation: 1, LeftKey: "a", RightKey: "a"},
		{LeftRelation: 2, RightRelation: 1, LeftKey: "b", RightKey: "b"},
		{
			LeftRelation: 2, RightRelation: 1,
			LeftKeys: []string{"a", "b"}, RightKeys: []string{"a", "b"},
		},
	}
	connecting := []int{1, 2, 3, 4}
	redundant := joinOrderRedundantConnectingEqualities(
		2, 1, connecting, []int{0, 1}, predicates)
	if redundant == nil {
		t.Fatal("expected a valid equality closure")
	}
	if !redundant[2] {
		t.Fatal("transitively implied a=a equality was not recognized")
	}
	if redundant[3] {
		t.Fatal("independent b=b equality was incorrectly treated as redundant")
	}
	if redundant[4] {
		t.Fatal("composite equality with an independent component was treated as redundant")
	}
}

// TestJoinOrderRedundantCompositeEqualityRequiresEveryComponent checks that
// composite equalities are redundant only when every aligned key pair is
// already in the same equality class.
func TestJoinOrderRedundantCompositeEqualityRequiresEveryComponent(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{
			LeftRelation: 0, RightRelation: 1,
			LeftKeys: []string{"tenant", "region"}, RightKeys: []string{"tenant", "region"},
		},
		{
			LeftRelation: 2, RightRelation: 0,
			LeftKeys: []string{"tenant", "region"}, RightKeys: []string{"tenant", "region"},
		},
		{
			LeftRelation: 2, RightRelation: 1,
			LeftKeys: []string{"tenant", "region"}, RightKeys: []string{"tenant", "region"},
		},
		{
			LeftRelation: 2, RightRelation: 1,
			LeftKeys: []string{"tenant", "region"}, RightKeys: []string{"tenant", "country"},
		},
	}
	connecting := []int{1, 2, 3}
	redundant := joinOrderRedundantConnectingEqualities(
		2, 1, connecting, []int{0, 1}, predicates)
	if !redundant[2] {
		t.Fatal("fully implied composite equality was not recognized")
	}
	if redundant[3] {
		t.Fatal("composite equality with a non-implied region/country pair was treated as redundant")
	}
}
