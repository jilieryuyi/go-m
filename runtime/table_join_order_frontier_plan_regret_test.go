package runtime

import (
	"fmt"
	"math/bits"
	"math/rand"
	"sort"
	"testing"
)

// TestJoinOrderFrontierCapacityEndToEndRegret connects the diagnostic
// frontier-capacity ceiling to the production transition engine, then compares
// each completed plan with the independent exhaustive connected-order oracle.
func TestJoinOrderFrontierCapacityEndToEndRegret(t *testing.T) {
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
			if len(oracle.order) != relationCount {
				t.Fatalf("exhaustive oracle returned incomplete order: %v", oracle.order)
			}
			t.Logf("oracle shape=%s complete_orders=%d visited_prefixes=%d legal_transitions=%d work=%d",
				fixture.name, completeOrders, visitedPrefixes, legalTransitions, oracle.work)

			for _, capacity := range []int{1, 2, 4, 8, 16, 32, 64, 128, 256} {
				diagnostics := new(joinOrderFrontierDiagnostics)
				plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
					relations, predicates, nil, capacity, diagnostics)
				if err != nil {
					t.Fatalf("capacity %d: %v", capacity, err)
				}
				if len(plan.RelationOrder) != relationCount {
					t.Fatalf("capacity %d produced incomplete order %v", capacity, plan.RelationOrder)
				}
				if plan.EstimatedWork < oracle.work {
					t.Fatalf("capacity %d work %d is below exhaustive oracle %d; estimator models diverged",
						capacity, plan.EstimatedWork, oracle.work)
				}
				regret := plan.EstimatedWork - oracle.work
				regretPermille := float64(0)
				if oracle.work > 0 {
					regretPermille = float64(regret) / float64(oracle.work) * 1000
				}
				stageEvents := make(map[int]int)
				for _, event := range diagnostics.RetentionEvents {
					if event.SubsetMask == 0 || event.SubsetMask >= (1<<relationCount) {
						t.Fatalf("shape %s capacity %d invalid retention subset: %+v",
							fixture.name, capacity, event)
					}
					stageSize := 0
					for mask := event.SubsetMask; mask != 0; mask >>= 1 {
						stageSize += int(mask & 1)
					}
					if stageSize < 2 || stageSize > relationCount ||
						event.CandidateCount <= event.Budget || event.Budget <= 0 ||
						event.BoundaryGap > event.WorkSpread {
						t.Fatalf("shape %s capacity %d invalid retention event: %+v",
							fixture.name, capacity, event)
					}
					stageEvents[stageSize]++
				}
				if len(diagnostics.RetentionEvents) != diagnostics.RetentionBoundaryGapEvents {
					t.Fatalf("shape %s capacity %d retention event mismatch: events=%d aggregate=%d",
						fixture.name, capacity, len(diagnostics.RetentionEvents),
						diagnostics.RetentionBoundaryGapEvents)
				}
				t.Logf("topology_summary shape=%s edges=%d capacity=%d work=%d oracle=%d regret=%d regret_permille=%.3f heuristic=%t peak_candidates=%d prune_events=%d capacity_limited=%d retention_events=%d stage_events=%v order=%v",
					fixture.name, len(fixture.edges), capacity, plan.EstimatedWork, oracle.work,
					regret, regretPermille, plan.UsedHeuristic, diagnostics.PeakCandidates,
					diagnostics.PruneEvents, diagnostics.CapacityLimitedEvents,
					len(diagnostics.RetentionEvents), stageEvents, plan.RelationOrder)
			}

			// Compare one deliberately non-uniform stage policy with a fixed
			// capacity baseline. The policy is experimental: this test measures
			// quality/cost and does not assume it must win on every topology.
			const fixedCapacity = 32
			fixedDiagnostics := new(joinOrderFrontierDiagnostics)
			fixedPlan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
				relations, predicates, nil, fixedCapacity, fixedDiagnostics)
			if err != nil {
				t.Fatalf("fixed baseline: %v", err)
			}
			stageLimits := map[int]int{2: 16, 3: 24, 4: 32, 5: 64, 6: 64}
			dynamicDiagnostics := new(joinOrderFrontierDiagnostics)
			dynamicPlan, err := optimizeInnerJoinOrderWithStageFrontierLimits(
				relations, predicates, nil, 0, stageLimits, dynamicDiagnostics)
			if err != nil {
				t.Fatalf("stage-limited policy: %v", err)
			}
			if len(dynamicPlan.RelationOrder) != relationCount ||
				dynamicPlan.EstimatedWork < oracle.work {
				t.Fatalf("stage-limited policy returned invalid plan: work=%d oracle=%d order=%v",
					dynamicPlan.EstimatedWork, oracle.work, dynamicPlan.RelationOrder)
			}
			fixedRegret := fixedPlan.EstimatedWork - oracle.work
			dynamicRegret := dynamicPlan.EstimatedWork - oracle.work
			t.Logf("stage_policy_comparison shape=%s policy=%v fixed_capacity=%d fixed_work=%d fixed_regret=%d fixed_peak=%d dynamic_work=%d dynamic_regret=%d dynamic_peak=%d dynamic_capacity_limited=%d",
				fixture.name, stageLimits, fixedCapacity, fixedPlan.EstimatedWork,
				fixedRegret, fixedDiagnostics.PeakCandidates, dynamicPlan.EstimatedWork,
				dynamicRegret, dynamicDiagnostics.PeakCandidates,
				dynamicDiagnostics.CapacityLimitedEvents)
		})
	}
}


// TestJoinOrderFrontierCapacityRandomGraphRegret broadens the capacity matrix
// beyond hand-picked topologies. Diagnostics prove that the configured cap
// actually constrained at least one frontier instead of merely being tested
// as an inert parameter.
func TestJoinOrderFrontierCapacityRandomGraphRegret(t *testing.T) {
	const relationCount = 8
	capacities := []int{1, 4, 16, 32, 64, 128, 256}
	type stageAggregate struct {
		events int
		totalBoundaryGap uint64
		maxBoundaryGap uint64
		maxWorkSpread uint64
		totalCandidates int
		totalBudget int
	}
	type capacityAggregate struct {
		runs int
		zeroRegretRuns int
		totalRegret uint64
		maxRegret uint64
		capacityLimitedEvents int
		stages map[int]stageAggregate
	}
	aggregates := make(map[int]*capacityAggregate, len(capacities))
	for _, capacity := range capacities {
		aggregates[capacity] = &capacityAggregate{stages: make(map[int]stageAggregate)}
	}
	type adaptiveStageAggregate struct {
		expansionEvents int
		expansionSlots int
		gapNarrowedEvents int
		gapBenefit uint64
		gapNotNarrowedEvents int
		expandedRuns int
		regretImprovedRuns int
		noRegretWinRuns int
	}
	type densityAggregate struct {
		runs int
		totalEdges int
		totalMinDegree int
		totalMaxDegree int
		totalLeafRelations int
		totalCycleRank int
		expansionEvents int
		expansionSlots int
		gapNarrowedEvents int
		gapBenefit uint64
		expandedRuns int
		regretImprovedRuns int
		noRegretWinRuns int
		stages map[int]*adaptiveStageAggregate
	}
	type structuralAggregate struct {
		runs int
		totalLeaves int
		totalCycleRank int
		expansionRuns int
		expansionEvents int
		fixedRegret uint64
		adaptiveRegret uint64
		adaptiveWins int
		adaptiveTies int
		adaptiveLosses int
	}
	type policyAggregate struct {
		runs int
		dynamicWins int
		ties int
		dynamicLosses int
		fixedRegret uint64
		dynamicRegret uint64
		fixedCandidates int
		dynamicCandidates int
		fixedPeak int
		dynamicPeak int
		adaptiveWins int
		adaptiveTies int
		adaptiveLosses int
		adaptiveRegret uint64
		adaptiveCandidates int
		adaptivePeak int
		adaptiveBudgetEvents int
		adaptiveBaselineBudget int
		adaptiveFinalBudget int
		adaptiveBudgetExpansions int
		adaptiveBudgetContractions int
		adaptiveBudgetUnchanged int
		adaptiveBaselineGapTotal uint64
		adaptiveFinalGapTotal uint64
		adaptiveGapNarrowed int
		adaptiveGapWidened int
		adaptiveGapUnchanged int
		adaptiveGapNarrowingTotal uint64
		adaptiveGapWideningTotal uint64
		adaptiveExpansionSlots int
		adaptiveExpansionGapNarrowed int
		adaptiveExpansionNoNarrowing int
		adaptiveExpansionGapBenefit uint64
		adaptiveContractionSlots int
		adaptiveContractionGapWidened int
		adaptiveExpansionRuns int
		adaptiveExpansionNoRegretWinRuns int
		adaptiveExpansionRegretImprovedRuns int
		adaptiveExpansionRunSlots int
		adaptiveExpansionNoWinSlots int
		adaptiveStages map[int]*adaptiveStageAggregate
	}
	policyStats := &policyAggregate{adaptiveStages: make(map[int]*adaptiveStageAggregate)}
	densityStats := make(map[string]*densityAggregate)
	structuralStats := make(map[string]*structuralAggregate)
	anyCapacityLimited := false
	prunedPairs := 0
	limitedCapacityOnePairs := 0
	for seed := int64(1); seed <= 4; seed++ {
		t.Run(fmt.Sprintf("seed_%02d", seed), func(t *testing.T) {
			random := rand.New(rand.NewSource(seed))
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("s%02d_r%d", seed, i),
					Rows: uint64(400 + random.Intn(2600)),
					DistinctKeys: make(map[string]uint64),
				}
			}
			type edge struct{ left, right int }
			edges := make([]edge, 0, relationCount*2)
			// A chain guarantees connectivity; seeded extra edges vary density
			// without introducing non-deterministic test fixtures.
			for i := 1; i < relationCount; i++ {
				edges = append(edges, edge{i - 1, i})
			}
			for i := 0; i < relationCount; i++ {
				for j := i + 2; j < relationCount; j++ {
					if random.Intn(100) < 38 {
						edges = append(edges, edge{i, j})
					}
				}
			}
			density := "dense"
			if len(edges)-relationCount+1 <= 5 {
				density = "sparse"
			}
			degrees := make([]int, relationCount)
			for _, e := range edges {
				degrees[e.left]++
				degrees[e.right]++
			}
			minDegree := relationCount
			maxDegree := 0
			leafRelations := 0
			degreeSum := 0
			for _, degree := range degrees {
				if degree < minDegree { minDegree = degree }
				if degree > maxDegree { maxDegree = degree }
				if degree == 1 { leafRelations++ }
				degreeSum += degree
			}
			cycleRank := len(edges) - relationCount + 1 // connected by construction
			if degreeSum != 2*len(edges) || minDegree < 1 || cycleRank < 0 {
				t.Fatalf("seed %d has invalid connected-graph metrics: degree_sum=%d edges=%d min_degree=%d cycle_rank=%d",
					seed, degreeSum, len(edges), minDegree, cycleRank)
			}
			topology := "distributed"
			if maxDegree <= 2 { topology = "low_degree" } else if maxDegree >= relationCount-2 { topology = "hub" }
			densityTopology := density + "_" + topology
			leafProfile := "no_leaves"
			if leafRelations > 0 { leafProfile = "some_leaves" }
			if leafRelations >= 3 { leafProfile = "many_leaves" }
			cycleProfile := "tree"
			if cycleRank > 0 { cycleProfile = "low_cycle" }
			if cycleRank >= 3 { cycleProfile = "cyclic" }
			structuralProfile := leafProfile + "_" + cycleProfile
			predicates := make([]JoinOrderPredicate, 0, len(edges))
			for edgeIndex, e := range edges {
				key := fmt.Sprintf("seed_%02d_edge_%02d", seed, edgeIndex)
				relations[e.left].DistinctKeys[key] = uint64(7 + random.Intn(180))
				relations[e.right].DistinctKeys[key] = uint64(7 + random.Intn(180))
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: e.left, RightRelation: e.right,
					LeftKey: key, RightKey: key,
				})
			}
			oracle, completeOrders, visitedPrefixes, legalTransitions :=
				exhaustiveJoinOrderOracle(relations, predicates)
			if len(oracle.order) != relationCount {
				t.Fatalf("seed %d oracle returned incomplete order %v", seed, oracle.order)
			}
			t.Logf("seed=%d edges=%d complete_orders=%d prefixes=%d transitions=%d oracle_work=%d",
				seed, len(edges), completeOrders, visitedPrefixes, legalTransitions, oracle.work)

			for _, capacity := range capacities {
				diagnostics := new(joinOrderFrontierDiagnostics)
				plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
					relations, predicates, nil, capacity, diagnostics)
				if err != nil {
					t.Fatalf("capacity %d: %v", capacity, err)
				}
				if len(plan.RelationOrder) != relationCount {
					t.Fatalf("capacity %d returned incomplete order %v", capacity, plan.RelationOrder)
				}
				if plan.EstimatedWork < oracle.work {
					t.Fatalf("capacity %d work %d below oracle %d", capacity, plan.EstimatedWork, oracle.work)
				}
				// Whether a bucket ever exceeds the production frontier
				// threshold depends on how statistics accumulate along each
				// order. On a dense graph with disjoint per-edge keys every
				// order of a subset produces the same statistics, so the DP
				// keeps a single state per subset and no bucket can grow: the
				// plan is then exact at every capacity. Pruning is therefore
				// only reachable for some seed/capacity pairs, and the sweep
				// records which ones so the aggregate assertions below can
				// require evidence that the production prune path did run.
				if diagnostics.PruneEvents > 0 {
					prunedPairs++
				}
				if capacity == 1 && diagnostics.CapacityLimitedEvents > 0 {
					limitedCapacityOnePairs++
				}
				if diagnostics.CapacityLimitedEvents > 0 {
					anyCapacityLimited = true
				}
				regret := plan.EstimatedWork - oracle.work
				aggregate := aggregates[capacity]
				aggregate.runs++
				if regret == 0 { aggregate.zeroRegretRuns++ }
				aggregate.totalRegret = saturatingAdd(aggregate.totalRegret, regret)
				if regret > aggregate.maxRegret { aggregate.maxRegret = regret }
				aggregate.capacityLimitedEvents += diagnostics.CapacityLimitedEvents
				for _, event := range diagnostics.RetentionEvents {
					if event.SubsetMask == 0 || event.SubsetMask >= (1<<relationCount) {
						t.Fatalf("capacity %d recorded invalid subset mask: %+v", capacity, event)
					}
					stageSize := 0
					for mask := event.SubsetMask; mask != 0; mask >>= 1 {
						stageSize += int(mask & 1)
					}
					if stageSize < 2 || stageSize > relationCount ||
						event.CandidateCount <= event.Budget || event.Budget <= 0 ||
						event.BoundaryGap > event.WorkSpread {
						t.Fatalf("capacity %d recorded invalid stage observation: %+v", capacity, event)
					}
					stage := aggregate.stages[stageSize]
					stage.events++
					stage.totalBoundaryGap = saturatingAdd(stage.totalBoundaryGap, event.BoundaryGap)
					if event.BoundaryGap > stage.maxBoundaryGap { stage.maxBoundaryGap = event.BoundaryGap }
					if event.WorkSpread > stage.maxWorkSpread { stage.maxWorkSpread = event.WorkSpread }
					stage.totalCandidates += event.CandidateCount
					stage.totalBudget += event.Budget
					aggregate.stages[stageSize] = stage
				}
				if len(diagnostics.RetentionEvents) != diagnostics.RetentionBoundaryGapEvents {
					t.Fatalf("capacity %d retention event mismatch: events=%d aggregate=%d",
						capacity, len(diagnostics.RetentionEvents), diagnostics.RetentionBoundaryGapEvents)
				}
				t.Logf("seed=%d capacity=%d work=%d oracle=%d regret=%d heuristic=%t prune_events=%d capacity_limited=%d peak_candidates=%d before=%d after=%d order=%v",
					seed, capacity, plan.EstimatedWork, oracle.work, regret, plan.UsedHeuristic,
					diagnostics.PruneEvents, diagnostics.CapacityLimitedEvents,
					diagnostics.PeakCandidates, diagnostics.CandidatesBeforeRetention,
					diagnostics.CandidatesAfterRetention, plan.RelationOrder)
				permutedRelations := make([]JoinOrderRelation, relationCount)
				oldToNew := make([]int, relationCount)
				for old := range relations {
					newIndex := relationCount - old - 1
					permutedRelations[newIndex] = relations[old]
					oldToNew[old] = newIndex
				}
				permutedPredicates := make([]JoinOrderPredicate, len(predicates))
				for index, predicate := range predicates {
					predicate.LeftRelation = oldToNew[predicate.LeftRelation]
					predicate.RightRelation = oldToNew[predicate.RightRelation]
					permutedPredicates[index] = predicate
				}
				permutedPlan, err := optimizeInnerJoinOrderWithFrontierLimit(
					permutedRelations, permutedPredicates, nil, capacity)
				if err != nil {
					t.Fatalf("capacity %d permuted input: %v", capacity, err)
				}
				orderNames := func(candidate JoinOrderPlan, input []JoinOrderRelation) []string {
					names := make([]string, len(candidate.RelationOrder))
					for index, relationIndex := range candidate.RelationOrder {
						names[index] = input[relationIndex].Name
					}
					return names
				}
				if plan.EstimatedWork != permutedPlan.EstimatedWork ||
					plan.UsedHeuristic != permutedPlan.UsedHeuristic ||
					fmt.Sprint(orderNames(plan, relations)) != fmt.Sprint(orderNames(permutedPlan, permutedRelations)) {
					t.Fatalf("capacity %d changed under relation permutation: work/order/heuristic %d/%v/%t vs %d/%v/%t",
						capacity, plan.EstimatedWork, orderNames(plan, relations), plan.UsedHeuristic,
						permutedPlan.EstimatedWork, orderNames(permutedPlan, permutedRelations), permutedPlan.UsedHeuristic)
				}
			}

			const fixedPolicyCapacity = 32
			fixedDiagnostics := new(joinOrderFrontierDiagnostics)
			fixedPolicyPlan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
				relations, predicates, nil, fixedPolicyCapacity, fixedDiagnostics)
			if err != nil {
				t.Fatalf("fixed policy: %v", err)
			}
			stagePolicy := map[int]int{2: 8, 3: 16, 4: 24, 5: 32, 6: 48, 7: 64, 8: 64}
			dynamicDiagnostics := new(joinOrderFrontierDiagnostics)
			dynamicPolicyPlan, err := optimizeInnerJoinOrderWithStageFrontierLimits(
				relations, predicates, nil, 0, stagePolicy, dynamicDiagnostics)
			if err != nil {
				t.Fatalf("stage policy: %v", err)
			}
			adaptiveDiagnostics := new(joinOrderFrontierDiagnostics)
			adaptivePlan, err := optimizeInnerJoinOrderWithAdaptiveFrontierBudget(
				relations, predicates, nil, 64, nil, adaptiveDiagnostics)
			if err != nil {
				t.Fatalf("adaptive boundary-gap policy: %v", err)
			}
			seedExpansionSlots := 0
			seedExpansionEvents := 0
			seedStageExpansion := make(map[int]*adaptiveStageAggregate)
			for _, event := range adaptiveDiagnostics.RetentionEvents {
				if event.BaselineBudget <= 0 || event.Budget <= 0 ||
					event.Budget > event.CandidateCount ||
					event.Budget > 64 ||
					event.Budget > event.BaselineBudget*2 {
					t.Fatalf("adaptive policy produced invalid baseline/final budget: %+v", event)
				}
				if event.FinalBoundaryGap != event.BoundaryGap ||
					event.BaselineBoundaryGap > event.WorkSpread ||
					event.FinalBoundaryGap > event.WorkSpread {
					t.Fatalf("adaptive policy produced invalid cutoff-gap diagnostics: %+v", event)
				}
				policyStats.adaptiveBaselineGapTotal = saturatingAdd(policyStats.adaptiveBaselineGapTotal, event.BaselineBoundaryGap)
				policyStats.adaptiveFinalGapTotal = saturatingAdd(policyStats.adaptiveFinalGapTotal, event.FinalBoundaryGap)
				switch {
				case event.FinalBoundaryGap < event.BaselineBoundaryGap:
					policyStats.adaptiveGapNarrowed++
					policyStats.adaptiveGapNarrowingTotal = saturatingAdd(policyStats.adaptiveGapNarrowingTotal, event.BaselineBoundaryGap-event.FinalBoundaryGap)
				case event.FinalBoundaryGap > event.BaselineBoundaryGap:
					policyStats.adaptiveGapWidened++
					policyStats.adaptiveGapWideningTotal = saturatingAdd(policyStats.adaptiveGapWideningTotal, event.FinalBoundaryGap-event.BaselineBoundaryGap)
				default:
					policyStats.adaptiveGapUnchanged++
				}
				if event.Budget > event.BaselineBudget {
					stageSize := bits.OnesCount(uint(event.SubsetMask))
					stageStats := seedStageExpansion[stageSize]
					if stageStats == nil {
						stageStats = new(adaptiveStageAggregate)
						seedStageExpansion[stageSize] = stageStats
					}
					stageStats.expansionEvents++
					extraSlots := event.Budget - event.BaselineBudget
					stageStats.expansionSlots += extraSlots
					if event.FinalBoundaryGap < event.BaselineBoundaryGap {
						stageStats.gapNarrowedEvents++
						stageStats.gapBenefit = saturatingAdd(stageStats.gapBenefit,
							event.BaselineBoundaryGap-event.FinalBoundaryGap)
					} else {
						stageStats.gapNotNarrowedEvents++
					}
					seedExpansionSlots += extraSlots
					seedExpansionEvents++
					policyStats.adaptiveExpansionSlots += extraSlots
					if event.FinalBoundaryGap < event.BaselineBoundaryGap {
						policyStats.adaptiveExpansionGapNarrowed++
						policyStats.adaptiveExpansionGapBenefit = saturatingAdd(
							policyStats.adaptiveExpansionGapBenefit,
							event.BaselineBoundaryGap-event.FinalBoundaryGap)
					} else {
						policyStats.adaptiveExpansionNoNarrowing++
					}
				}
				if event.Budget < event.BaselineBudget {
					policyStats.adaptiveContractionSlots += event.BaselineBudget-event.Budget
					if event.FinalBoundaryGap > event.BaselineBoundaryGap {
						policyStats.adaptiveContractionGapWidened++
					}
				}
				policyStats.adaptiveBudgetEvents++
				policyStats.adaptiveBaselineBudget += event.BaselineBudget
				policyStats.adaptiveFinalBudget += event.Budget
				switch {
				case event.Budget > event.BaselineBudget:
					policyStats.adaptiveBudgetExpansions++
				case event.Budget < event.BaselineBudget:
					policyStats.adaptiveBudgetContractions++
				default:
					policyStats.adaptiveBudgetUnchanged++
				}
			}
			if fixedPolicyPlan.EstimatedWork < oracle.work ||
				dynamicPolicyPlan.EstimatedWork < oracle.work ||
				adaptivePlan.EstimatedWork < oracle.work ||
				len(dynamicPolicyPlan.RelationOrder) != relationCount ||
				len(adaptivePlan.RelationOrder) != relationCount {
				t.Fatalf("invalid policy result: fixed=%d dynamic=%d oracle=%d order=%v",
					fixedPolicyPlan.EstimatedWork, dynamicPolicyPlan.EstimatedWork,
					oracle.work, dynamicPolicyPlan.RelationOrder)
			}
			fixedRegret := fixedPolicyPlan.EstimatedWork - oracle.work
			dynamicRegret := dynamicPolicyPlan.EstimatedWork - oracle.work
			adaptiveRegret := adaptivePlan.EstimatedWork - oracle.work
			structuralSummary := structuralStats[structuralProfile]
			if structuralSummary == nil {
				structuralSummary = new(structuralAggregate)
				structuralStats[structuralProfile] = structuralSummary
			}
			structuralSummary.runs++
			structuralSummary.totalLeaves += leafRelations
			structuralSummary.totalCycleRank += cycleRank
			structuralSummary.fixedRegret = saturatingAdd(structuralSummary.fixedRegret, fixedRegret)
			structuralSummary.adaptiveRegret = saturatingAdd(structuralSummary.adaptiveRegret, adaptiveRegret)
			if seedExpansionEvents > 0 {
				structuralSummary.expansionRuns++
				structuralSummary.expansionEvents += seedExpansionEvents
			}
			switch {
			case adaptiveRegret < fixedRegret:
				structuralSummary.adaptiveWins++
			case adaptiveRegret == fixedRegret:
				structuralSummary.adaptiveTies++
			default:
				structuralSummary.adaptiveLosses++
			}
			densitySummary := densityStats[densityTopology]
			if densitySummary == nil {
				densitySummary = &densityAggregate{stages: make(map[int]*adaptiveStageAggregate)}
				densityStats[densityTopology] = densitySummary
			}
			densitySummary.runs++
			densitySummary.totalEdges += len(edges)
			densitySummary.totalMinDegree += minDegree
			densitySummary.totalMaxDegree += maxDegree
			densitySummary.totalLeafRelations += leafRelations
			densitySummary.totalCycleRank += cycleRank
			densitySummary.expansionEvents += seedExpansionEvents
			densitySummary.expansionSlots += seedExpansionSlots
			if seedExpansionEvents > 0 {
				densitySummary.expandedRuns++
				if adaptiveRegret < fixedRegret {
					densitySummary.regretImprovedRuns++
				} else {
					densitySummary.noRegretWinRuns++
				}
			}
			for stageSize, seedStageStats := range seedStageExpansion {
				densityStage := densitySummary.stages[stageSize]
				if densityStage == nil {
					densityStage = new(adaptiveStageAggregate)
					densitySummary.stages[stageSize] = densityStage
				}
				densityStage.expansionEvents += seedStageStats.expansionEvents
				densityStage.expansionSlots += seedStageStats.expansionSlots
				densityStage.gapNarrowedEvents += seedStageStats.gapNarrowedEvents
				densityStage.gapNotNarrowedEvents += seedStageStats.gapNotNarrowedEvents
				densitySummary.gapNarrowedEvents += seedStageStats.gapNarrowedEvents
				densityStage.gapBenefit = saturatingAdd(densityStage.gapBenefit, seedStageStats.gapBenefit)
				densitySummary.gapBenefit = saturatingAdd(densitySummary.gapBenefit, seedStageStats.gapBenefit)
				densityStage.expandedRuns++
				if adaptiveRegret < fixedRegret {
					densityStage.regretImprovedRuns++
				} else {
					densityStage.noRegretWinRuns++
				}
			}
			for stageSize, seedStageStats := range seedStageExpansion {
					stageStats := policyStats.adaptiveStages[stageSize]
					if stageStats == nil {
						stageStats = new(adaptiveStageAggregate)
						policyStats.adaptiveStages[stageSize] = stageStats
					}
					stageStats.expansionEvents += seedStageStats.expansionEvents
					stageStats.expansionSlots += seedStageStats.expansionSlots
					stageStats.gapNarrowedEvents += seedStageStats.gapNarrowedEvents
					stageStats.gapNotNarrowedEvents += seedStageStats.gapNotNarrowedEvents
					stageStats.gapBenefit = saturatingAdd(stageStats.gapBenefit, seedStageStats.gapBenefit)
					stageStats.expandedRuns++
					if adaptiveRegret < fixedRegret {
						stageStats.regretImprovedRuns++
					} else {
						stageStats.noRegretWinRuns++
					}
				}
			if seedExpansionEvents > 0 {
				policyStats.adaptiveExpansionRuns++
				policyStats.adaptiveExpansionRunSlots += seedExpansionSlots
				if adaptiveRegret < fixedRegret {
					policyStats.adaptiveExpansionRegretImprovedRuns++
				} else {
					policyStats.adaptiveExpansionNoRegretWinRuns++
					policyStats.adaptiveExpansionNoWinSlots += seedExpansionSlots
				}
			}
			policyStats.runs++
			policyStats.fixedRegret = saturatingAdd(policyStats.fixedRegret, fixedRegret)
			policyStats.dynamicRegret = saturatingAdd(policyStats.dynamicRegret, dynamicRegret)
			policyStats.fixedCandidates += fixedDiagnostics.CandidatesBeforeRetention
			policyStats.dynamicCandidates += dynamicDiagnostics.CandidatesBeforeRetention
			if fixedDiagnostics.PeakCandidates > policyStats.fixedPeak {
				policyStats.fixedPeak = fixedDiagnostics.PeakCandidates
			}
			if dynamicDiagnostics.PeakCandidates > policyStats.dynamicPeak {
				policyStats.dynamicPeak = dynamicDiagnostics.PeakCandidates
			}
			policyStats.adaptiveRegret = saturatingAdd(policyStats.adaptiveRegret, adaptiveRegret)
			policyStats.adaptiveCandidates += adaptiveDiagnostics.CandidatesBeforeRetention
			if adaptiveDiagnostics.PeakCandidates > policyStats.adaptivePeak {
				policyStats.adaptivePeak = adaptiveDiagnostics.PeakCandidates
			}
			switch {
			case adaptiveRegret < fixedRegret:
				policyStats.adaptiveWins++
			case adaptiveRegret == fixedRegret:
				policyStats.adaptiveTies++
			default:
				policyStats.adaptiveLosses++
			}
			switch {
			case dynamicRegret < fixedRegret:
				policyStats.dynamicWins++
			case dynamicRegret == fixedRegret:
				policyStats.ties++
			default:
				policyStats.dynamicLosses++
			}
			t.Logf("seed_policy_comparison seed=%d fixed_capacity=%d fixed_regret=%d fixed_candidates=%d fixed_peak=%d stage_policy=%v stage_regret=%d stage_candidates=%d stage_peak=%d adaptive_regret=%d adaptive_candidates=%d adaptive_peak=%d adaptive_boundary_events=%d adaptive_expansion_events=%d adaptive_expansion_slots=%d adaptive_expansion_regret_improved=%t",
				seed, fixedPolicyCapacity, fixedRegret, fixedDiagnostics.CandidatesBeforeRetention,
				fixedDiagnostics.PeakCandidates, stagePolicy, dynamicRegret,
				dynamicDiagnostics.CandidatesBeforeRetention, dynamicDiagnostics.PeakCandidates,
				adaptiveRegret, adaptiveDiagnostics.CandidatesBeforeRetention,
				adaptiveDiagnostics.PeakCandidates, adaptiveDiagnostics.RetentionBoundaryGapEvents,
				seedExpansionEvents, seedExpansionSlots, adaptiveRegret < fixedRegret)
		})
	}
	if !anyCapacityLimited {
		t.Fatal("no generated fixture demonstrated an effective frontier capacity limit")
	}
	if prunedPairs == 0 {
		t.Fatal("no generated fixture reached the production frontier prune threshold")
	}
	if limitedCapacityOnePairs == 0 {
		t.Fatal("capacity 1 never constrained a frontier across the generated fixtures")
	}
	if policyStats.runs != 4 {
		t.Fatalf("stage policy comparison covered %d seeds, want 4", policyStats.runs)
	}
	if policyStats.adaptiveExpansionRuns !=
		policyStats.adaptiveExpansionRegretImprovedRuns+policyStats.adaptiveExpansionNoRegretWinRuns {
		t.Fatalf("adaptive expansion regret classification mismatch: runs=%d improved=%d no_win=%d",
			policyStats.adaptiveExpansionRuns, policyStats.adaptiveExpansionRegretImprovedRuns,
			policyStats.adaptiveExpansionNoRegretWinRuns)
	}
	if policyStats.adaptiveBudgetExpansions !=
		policyStats.adaptiveExpansionGapNarrowed+policyStats.adaptiveExpansionNoNarrowing {
		t.Fatalf("adaptive expansion classification mismatch: expansions=%d narrowed=%d no_narrowing=%d",
			policyStats.adaptiveBudgetExpansions, policyStats.adaptiveExpansionGapNarrowed,
			policyStats.adaptiveExpansionNoNarrowing)
	}
	t.Logf("random_frontier_policy_summary runs=%d stage_wins=%d stage_ties=%d stage_losses=%d adaptive_wins=%d adaptive_ties=%d adaptive_losses=%d fixed_mean_regret=%d stage_mean_regret=%d adaptive_mean_regret=%d fixed_mean_candidates=%d stage_mean_candidates=%d adaptive_mean_candidates=%d fixed_peak=%d stage_peak=%d adaptive_peak=%d adaptive_budget_events=%d adaptive_baseline_budget=%d adaptive_final_budget=%d adaptive_expansions=%d adaptive_contractions=%d adaptive_unchanged=%d adaptive_baseline_gap_total=%d adaptive_final_gap_total=%d adaptive_gap_narrowed=%d adaptive_gap_widened=%d adaptive_gap_unchanged=%d adaptive_gap_narrowing_total=%d adaptive_gap_widening_total=%d adaptive_expansion_slots=%d adaptive_expansion_gap_narrowed=%d adaptive_expansion_no_narrowing=%d adaptive_expansion_gap_benefit=%d adaptive_contraction_slots=%d adaptive_contraction_gap_widened=%d adaptive_expansion_runs=%d adaptive_expansion_regret_improved_runs=%d adaptive_expansion_no_regret_win_runs=%d adaptive_expansion_run_slots=%d adaptive_expansion_no_win_slots=%d",
		policyStats.runs, policyStats.dynamicWins, policyStats.ties, policyStats.dynamicLosses,
		policyStats.adaptiveWins, policyStats.adaptiveTies, policyStats.adaptiveLosses,
		policyStats.fixedRegret/uint64(policyStats.runs),
		policyStats.dynamicRegret/uint64(policyStats.runs),
		policyStats.adaptiveRegret/uint64(policyStats.runs),
		policyStats.fixedCandidates/policyStats.runs,
		policyStats.dynamicCandidates/policyStats.runs,
		policyStats.adaptiveCandidates/policyStats.runs,
		policyStats.fixedPeak, policyStats.dynamicPeak, policyStats.adaptivePeak,
		policyStats.adaptiveBudgetEvents, policyStats.adaptiveBaselineBudget,
		policyStats.adaptiveFinalBudget, policyStats.adaptiveBudgetExpansions,
		policyStats.adaptiveBudgetContractions, policyStats.adaptiveBudgetUnchanged,
		policyStats.adaptiveBaselineGapTotal, policyStats.adaptiveFinalGapTotal,
		policyStats.adaptiveGapNarrowed, policyStats.adaptiveGapWidened, policyStats.adaptiveGapUnchanged,
		policyStats.adaptiveGapNarrowingTotal, policyStats.adaptiveGapWideningTotal,
		policyStats.adaptiveExpansionSlots, policyStats.adaptiveExpansionGapNarrowed,
		policyStats.adaptiveExpansionNoNarrowing, policyStats.adaptiveExpansionGapBenefit,
		policyStats.adaptiveContractionSlots, policyStats.adaptiveContractionGapWidened,
		policyStats.adaptiveExpansionRuns, policyStats.adaptiveExpansionRegretImprovedRuns,
		policyStats.adaptiveExpansionNoRegretWinRuns, policyStats.adaptiveExpansionRunSlots,
		policyStats.adaptiveExpansionNoWinSlots)
	structuralNames := make([]string, 0, len(structuralStats))
	for profile := range structuralStats {
		structuralNames = append(structuralNames, profile)
	}
	sort.Strings(structuralNames)
	for _, profile := range structuralNames {
		group := structuralStats[profile]
		if group.runs != group.adaptiveWins+group.adaptiveTies+group.adaptiveLosses {
			t.Fatalf("%s structural profile outcome accounting mismatch: %+v", profile, group)
		}
		t.Logf("adaptive_structural_profile_summary profile=%s runs=%d mean_leaves=%d mean_cycle_rank=%d expansion_runs=%d expansion_events=%d fixed_mean_regret=%d adaptive_mean_regret=%d adaptive_wins=%d adaptive_ties=%d adaptive_losses=%d",
			profile, group.runs, group.totalLeaves/group.runs, group.totalCycleRank/group.runs,
			group.expansionRuns, group.expansionEvents,
			group.fixedRegret/uint64(group.runs), group.adaptiveRegret/uint64(group.runs),
			group.adaptiveWins, group.adaptiveTies, group.adaptiveLosses)
	}
	densityNames := make([]string, 0, len(densityStats))
	for density := range densityStats {
		densityNames = append(densityNames, density)
	}
	sort.Strings(densityNames)
	for _, density := range densityNames {
		group := densityStats[density]
		if group.runs == 0 || group.expandedRuns != group.regretImprovedRuns+group.noRegretWinRuns {
			t.Fatalf("%s density run accounting mismatch: %+v", density, group)
		}
		if group.expansionEvents > 0 {
			if group.expansionSlots <= 0 {
				t.Fatalf("%s density has expansion events without extra slots", density)
			}
			gapBenefitPerSlot := group.gapBenefit / uint64(group.expansionSlots)
			t.Logf("adaptive_density_topology_summary group=%s runs=%d mean_edges=%d mean_min_degree=%d mean_max_degree=%d mean_leaf_relations=%d mean_cycle_rank=%d expanded_runs=%d expansion_events=%d expansion_slots=%d gap_narrowed_events=%d gap_benefit_total=%d gap_benefit_per_slot=%d regret_improved_runs=%d no_regret_win_runs=%d",
				density, group.runs, group.totalEdges/group.runs,
				group.totalMinDegree/group.runs, group.totalMaxDegree/group.runs,
				group.totalLeafRelations/group.runs, group.totalCycleRank/group.runs, group.expandedRuns,
				group.expansionEvents, group.expansionSlots, group.gapNarrowedEvents,
				group.gapBenefit, gapBenefitPerSlot, group.regretImprovedRuns, group.noRegretWinRuns)
		}
		groupStageSizes := make([]int, 0, len(group.stages))
		for stageSize := range group.stages {
			groupStageSizes = append(groupStageSizes, stageSize)
		}
		sort.Ints(groupStageSizes)
		for _, stageSize := range groupStageSizes {
			stage := group.stages[stageSize]
			if stage.expansionEvents != stage.gapNarrowedEvents+stage.gapNotNarrowedEvents ||
				stage.expandedRuns != stage.regretImprovedRuns+stage.noRegretWinRuns {
				t.Fatalf("%s density stage %d accounting mismatch: %+v", density, stageSize, stage)
			}
			if stage.expansionSlots <= 0 {
				t.Fatalf("%s density stage %d has no expansion slots", density, stageSize)
			}
			t.Logf("adaptive_density_stage_summary density=%s stage_size=%d expanded_runs=%d expansion_events=%d expansion_slots=%d gap_narrowed_events=%d gap_benefit_per_slot=%d regret_improved_runs=%d no_regret_win_runs=%d",
				density, stageSize, stage.expandedRuns, stage.expansionEvents,
				stage.expansionSlots, stage.gapNarrowedEvents,
				stage.gapBenefit/uint64(stage.expansionSlots),
				stage.regretImprovedRuns, stage.noRegretWinRuns)
		}
	}
	if len(densityStats) < 2 {
		t.Fatalf("seeded fixtures did not cover multiple density groups: %v", densityNames)
	}
	stageSizes := make([]int, 0, len(policyStats.adaptiveStages))
	for stageSize := range policyStats.adaptiveStages {
		stageSizes = append(stageSizes, stageSize)
	}
	sort.Ints(stageSizes)
	for _, stageSize := range stageSizes {
		stage := policyStats.adaptiveStages[stageSize]
		if stage.expansionEvents != stage.gapNarrowedEvents+stage.gapNotNarrowedEvents {
			t.Fatalf("stage %d gap classification mismatch: expansions=%d narrowed=%d not_narrowed=%d",
				stageSize, stage.expansionEvents, stage.gapNarrowedEvents, stage.gapNotNarrowedEvents)
		}
		if stage.expansionSlots <= 0 || stage.expansionEvents <= 0 {
			t.Fatalf("stage %d has invalid expansion accounting: events=%d slots=%d",
				stageSize, stage.expansionEvents, stage.expansionSlots)
		}
		if stage.expandedRuns != stage.regretImprovedRuns+stage.noRegretWinRuns {
			t.Fatalf("stage %d expansion regret classification mismatch: expanded=%d improved=%d no_win=%d",
				stageSize, stage.expandedRuns, stage.regretImprovedRuns, stage.noRegretWinRuns)
		}
		gapBenefitPerSlot := stage.gapBenefit / uint64(stage.expansionSlots)
		gapNarrowedPermille := stage.gapNarrowedEvents * 1000 / stage.expansionEvents
		t.Logf("adaptive_stage_budget_summary stage_size=%d expanded_runs=%d expansion_events=%d expansion_slots=%d avg_slots_per_event=%d gap_narrowed_events=%d gap_not_narrowed_events=%d gap_benefit_total=%d gap_benefit_per_slot=%d gap_narrowed_permille=%d regret_improved_runs=%d no_regret_win_runs=%d",
			stageSize, stage.expandedRuns, stage.expansionEvents, stage.expansionSlots,
			stage.expansionSlots/stage.expansionEvents, stage.gapNarrowedEvents,
			stage.gapNotNarrowedEvents, stage.gapBenefit, gapBenefitPerSlot,
			gapNarrowedPermille, stage.regretImprovedRuns, stage.noRegretWinRuns)
	}
	for _, capacity := range capacities {
		aggregate := aggregates[capacity]
		if aggregate.runs != 4 {
			t.Fatalf("capacity %d aggregated %d runs, want 4", capacity, aggregate.runs)
		}
		t.Logf("random_capacity_summary capacity=%d runs=%d zero_regret=%d/%d mean_regret=%d max_regret=%d capacity_limited_events=%d",
			capacity, aggregate.runs, aggregate.zeroRegretRuns, aggregate.runs,
			aggregate.totalRegret/uint64(aggregate.runs), aggregate.maxRegret,
			aggregate.capacityLimitedEvents)
		for stageSize := 2; stageSize <= relationCount; stageSize++ {
			stage := aggregate.stages[stageSize]
			if stage.events == 0 { continue }
			t.Logf("random_stage_summary capacity=%d relations=%d events=%d mean_boundary_gap=%d max_boundary_gap=%d max_work_spread=%d mean_candidates=%d mean_budget=%d",
				capacity, stageSize, stage.events,
				stage.totalBoundaryGap/uint64(stage.events), stage.maxBoundaryGap,
				stage.maxWorkSpread, stage.totalCandidates/stage.events,
				stage.totalBudget/stage.events)
		}
	}
}


// TestJoinOrderFrontierCapacityStatisticsProfileRegret measures the same
// connected dense graph under different cardinality and skew evidence. The
// exhaustive oracle remains independent of max-frequency ranking signals;
// this isolates whether those signals change bounded-search plan quality.
func TestJoinOrderAdaptiveFrontierBudgetByBoundaryGap(t *testing.T) {
	makeCandidates := func(works ...uint64) []joinOrderDPRankedState {
		candidates := make([]joinOrderDPRankedState, len(works))
		for i, work := range works {
			candidates[i] = joinOrderDPRankedState{state: joinOrderDPState{work: work}}
		}
		return candidates
	}
	tests := []struct {
		name string
		works []uint64
		base int
		want int
	}{
		{name: "ambiguous boundary expands", works: []uint64{1, 2, 3, 4, 5, 6, 7, 8}, base: 4, want: 6},
		{name: "sharp boundary contracts", works: []uint64{1, 2, 3, 4, 100, 101, 102, 103}, base: 4, want: 3},
		{name: "sharp boundary respects minimum budget", works: []uint64{1, 100, 101, 102}, base: 1, want: 1},
		{name: "larger sharp boundary contracts by bounded quarter", works: []uint64{1, 2, 3, 4, 5, 100, 101, 102, 103, 104}, base: 5, want: 4},
		{name: "flat work keeps bounded expansion", works: []uint64{9, 9, 9, 9, 9, 9, 9, 9}, base: 4, want: 6},
		{name: "cannot exceed candidates", works: []uint64{1, 2, 3, 4, 5}, base: 4, want: 4},
		{name: "invalid base is unchanged", works: []uint64{1, 2, 3}, base: 0, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := adjustJoinOrderFrontierBudgetByBoundaryGap(makeCandidates(tt.works...), tt.base)
			if got != tt.want {
				t.Fatalf("adjusted budget = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestJoinOrderAdaptiveFrontierBudgetBoundsAndInputImmutability(t *testing.T) {
	for base := 1; base <= 32; base++ {
		for count := base + 2; count <= base*4+3; count++ {
			candidates := make([]joinOrderDPRankedState, count)
			before := make([]uint64, count)
			for i := range candidates {
				work := uint64((i*37 + count*11) % 101)
				candidates[i] = joinOrderDPRankedState{state: joinOrderDPState{work: work}}
				before[i] = work
			}
			got := adjustJoinOrderFrontierBudgetByBoundaryGap(candidates, base)
			lower := base - base/4
			if lower < 1 { lower = 1 }
			upper := count
			if base <= count/2 { upper = base * 2 }
			if got < lower || got > upper {
				t.Fatalf("base=%d candidates=%d adjusted=%d outside [%d,%d]",
					base, count, got, lower, upper)
			}
			for i := range candidates {
				if candidates[i].state.work != before[i] {
					t.Fatalf("base=%d candidates=%d mutated input at index %d",
						base, count, i)
				}
			}
		}
	}
}

func TestJoinOrderFrontierDiagnosticsPreserveAdaptiveBudgetDecision(t *testing.T) {
	// Retention diagnostics are only recorded for a subset whose generated
	// frontier is actually truncated, which requires more than one
	// non-dominated state per subset. A full clique collapses to a single
	// Pareto state per subset, so retention never triggers there. This fixture
	// is a star instead: the hub connects to every leaf and the leaves connect
	// to nothing else, so leaves stay interchangeable in connectivity while
	// differing in cost, which keeps a genuine rows/work trade-off alive.
	const relationCount = 8
	rowCounts := [relationCount]uint64{500, 1300, 800, 1700, 1100, 600, 1500, 900}
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("adaptive_diag_r%d", i),
			Rows: rowCounts[i],
			DistinctKeys: make(map[string]uint64),
			MaxKeyFrequency: make(map[string]uint64),
		}
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for leaf := 1; leaf < relationCount; leaf++ {
		key := fmt.Sprintf("adaptive_diag_hub_%d", leaf)
		relations[0].DistinctKeys[key] = uint64(11 + (leaf*17)%97)
		relations[leaf].DistinctKeys[key] = uint64(13 + (leaf*23)%89)
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: 0, RightRelation: leaf, LeftKey: key, RightKey: key,
		})
	}
	// Feedback well below full confidence keeps the feedback-derived baseline
	// budget under the global ceiling, which is what lets the boundary-gap
	// adjustment expand it. Feedback at or above the ceiling is clamped away by
	// the caller's limit and would never be observable here.
	feedbackByStage := make(map[string]JoinOrderStageFeedback, relationCount*relationCount)
	for left := 0; left < relationCount; left++ {
		for right := 0; right < relationCount; right++ {
			if left == right { continue }
			fingerprint, fingerprintErr := joinOrderStageFingerprint(
				relations, predicates, []int{left, right})
			if fingerprintErr != nil { continue }
			feedbackByStage[fingerprint] = JoinOrderStageFeedback{
				StageFingerprint: fingerprint,
				ObservedRows: uint64(20 + left*7 + right*3),
				WeightPercent: 10,
				SampleCount: 8,
			}
		}
	}
	diagnostics := new(joinOrderFrontierDiagnostics)
	_, err := optimizeInnerJoinOrderWithAdaptiveFrontierBudget(
		relations, predicates, feedbackByStage, 64, nil, diagnostics,
	)
	if err != nil {
		t.Fatalf("adaptive optimizer: %v", err)
	}
	if len(diagnostics.RetentionEvents) == 0 {
		t.Fatal("expected retention events")
	}
	expansions := 0
	for i, event := range diagnostics.RetentionEvents {
		if event.BaselineBudget <= 0 {
			t.Fatalf("event %d has invalid baseline budget %d", i, event.BaselineBudget)
		}
		if event.Budget <= 0 || event.Budget > event.CandidateCount {
			t.Fatalf("event %d has invalid final budget %d for %d candidates", i, event.Budget, event.CandidateCount)
		}
		if event.Budget > event.BaselineBudget*2 {
			t.Fatalf("event %d exceeded adaptive expansion bound: baseline=%d final=%d", i, event.BaselineBudget, event.Budget)
		}
		if event.Budget > 64 {
			t.Fatalf("event %d exceeded global hard cap: %d", i, event.Budget)
		}
		if event.Budget > event.BaselineBudget {
			expansions++
		}
	}
	// The bound checks above are vacuous unless the adaptive pass actually
	// moved a feedback-derived baseline, so require at least one observable
	// adjustment. The single global ceiling also masks the feedback budget
	// whenever the two coincide, which is why this fixture keeps feedback
	// confidence low and the limit high.
	if expansions == 0 {
		t.Fatalf("adaptive budget never moved beyond its baseline across %d retention events",
			len(diagnostics.RetentionEvents))
	}
}

func TestJoinOrderFrontierCapacityStatisticsProfileRegret(t *testing.T) {
	const relationCount = 8
	profiles := []struct {
		name string
		rowsBase uint64
		rowsStep uint64
		ndvBase uint64
		ndvStep uint64
		skewNumerator uint64
	}{
		{name: "low_ndv_uniform", rowsBase: 700, rowsStep: 90, ndvBase: 8, ndvStep: 3, skewNumerator: 1},
		{name: "high_ndv_uniform", rowsBase: 700, rowsStep: 90, ndvBase: 180, ndvStep: 17, skewNumerator: 1},
		{name: "moderate_skew", rowsBase: 700, rowsStep: 90, ndvBase: 80, ndvStep: 11, skewNumerator: 8},
		{name: "high_skew", rowsBase: 700, rowsStep: 90, ndvBase: 80, ndvStep: 11, skewNumerator: 24},
		{name: "extreme_skew", rowsBase: 700, rowsStep: 90, ndvBase: 80, ndvStep: 11, skewNumerator: 65},
	}
	capacities := []int{0, 1, 4, 16, 32, 64, 128}
	for profileIndex, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("profile_%d_r%d", profileIndex, i),
					Rows: profile.rowsBase + uint64(i)*profile.rowsStep,
					DistinctKeys: make(map[string]uint64),
					MaxKeyFrequency: make(map[string]uint64),
				}
			}
			predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
			maxFrequencySkewRatio := uint64(1)
			// Every relation joins on one key per pair, so the distinct-key and
			// frequency sets are the same for every subset of a given relation
			// set. Join rows then depend only on the subset, which collapses the
			// subset DP to a single state per subset and leaves the exact optimum
			// reachable at every frontier capacity. Regret is therefore zero by
			// construction; what these profiles exercise is that pruning stays
			// correct (nothing is Pareto-dominated away) under each statistics
			// shape, so the planner must still run the production prune path.
			for left := 0; left < relationCount; left++ {
				for right := left + 1; right < relationCount; right++ {
					key := fmt.Sprintf("p%d_e%d_%d", profileIndex, left, right)
					leftNDV := profile.ndvBase + uint64((left*13+right*7)%int(profile.ndvStep+1))
					rightNDV := profile.ndvBase + uint64((right*11+left*5)%int(profile.ndvStep+1))
					relations[left].DistinctKeys[key] = minUint64(leftNDV, relations[left].Rows)
					relations[right].DistinctKeys[key] = minUint64(rightNDV, relations[right].Rows)
					leftFrequency := uint64(1)
					rightFrequency := uint64(1)
					if profile.skewNumerator > 1 {
						leftFrequency = minUint64(relations[left].Rows, relations[left].Rows*profile.skewNumerator/100)
						rightFrequency = minUint64(relations[right].Rows, relations[right].Rows*(profile.skewNumerator+uint64((left+right)%9))/100)
					}
					relations[left].MaxKeyFrequency[key] = leftFrequency
					relations[right].MaxKeyFrequency[key] = rightFrequency
					if leftFrequency == 0 || rightFrequency == 0 ||
						leftFrequency > relations[left].Rows || rightFrequency > relations[right].Rows {
						t.Fatalf("invalid key frequency bounds for %s: left=%d/%d right=%d/%d",
							key, leftFrequency, relations[left].Rows, rightFrequency, relations[right].Rows)
					}
					largerFrequency, smallerFrequency := leftFrequency, rightFrequency
					if largerFrequency < smallerFrequency {
						largerFrequency, smallerFrequency = smallerFrequency, largerFrequency
					}
					ratio := (largerFrequency + smallerFrequency - 1) / smallerFrequency
					if ratio > maxFrequencySkewRatio { maxFrequencySkewRatio = ratio }
					predicates = append(predicates, JoinOrderPredicate{
						LeftRelation: left, RightRelation: right, LeftKey: key, RightKey: key,
					})
				}
			}
			if profile.skewNumerator == 1 && maxFrequencySkewRatio != 1 {
				t.Fatalf("uniform profile %s unexpectedly has frequency skew ratio %d", profile.name, maxFrequencySkewRatio)
			}
			if profile.skewNumerator > 1 && maxFrequencySkewRatio <= 1 {
				t.Fatalf("skewed profile %s did not produce frequency skew", profile.name)
			}
			oracle, completeOrders, _, _ := exhaustiveJoinOrderOracle(relations, predicates)
			if len(oracle.order) != relationCount {
				t.Fatalf("oracle returned incomplete plan: %v", oracle.order)
			}
			type capacitySummary struct {
				zeroRegret int
				totalRegret uint64
				maxRegret uint64
				capacityLimited int
				largestWorkSpread uint64
				largestBoundaryGap uint64
				boundaryGapEvents int
				totalBoundaryGap uint64
				retentionEventCount int
			}
			summaries := make(map[int]capacitySummary, len(capacities))
			type stageSummary struct {
				events int
				totalBoundaryGap uint64
				maxBoundaryGap uint64
				maxWorkSpread uint64
				totalCandidates int
				totalBudget int
			}
			for _, capacity := range capacities {
				diagnostics := new(joinOrderFrontierDiagnostics)
				plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
					relations, predicates, nil, capacity, diagnostics)
				if err != nil {
					t.Fatalf("capacity %d: %v", capacity, err)
				}
				if len(plan.RelationOrder) != relationCount {
					t.Fatalf("capacity %d incomplete order %v", capacity, plan.RelationOrder)
				}
				if plan.EstimatedWork < oracle.work {
					t.Fatalf("capacity %d work %d below oracle %d", capacity, plan.EstimatedWork, oracle.work)
				}
				regret := plan.EstimatedWork - oracle.work
				summary := summaries[capacity]
				if regret == 0 {
					summary.zeroRegret++
				}
				summary.totalRegret = saturatingAdd(summary.totalRegret, regret)
				if regret > summary.maxRegret {
					summary.maxRegret = regret
				}
				summary.capacityLimited += diagnostics.CapacityLimitedEvents
				if diagnostics.LargestCandidateWorkSpread > summary.largestWorkSpread {
					summary.largestWorkSpread = diagnostics.LargestCandidateWorkSpread
				}
				if diagnostics.LargestRetentionBoundaryGap > summary.largestBoundaryGap {
					summary.largestBoundaryGap = diagnostics.LargestRetentionBoundaryGap
				}
				summary.boundaryGapEvents += diagnostics.RetentionBoundaryGapEvents
				summary.retentionEventCount += len(diagnostics.RetentionEvents)
				stageSummaries := make(map[int]stageSummary)
				for _, event := range diagnostics.RetentionEvents {
					if event.SubsetMask == 0 || event.SubsetMask >= (1<<relationCount) {
						t.Fatalf("capacity %d recorded invalid subset mask: %+v", capacity, event)
					}
					subsetSize := 0
					for mask := event.SubsetMask; mask != 0; mask >>= 1 {
						subsetSize += int(mask & 1)
					}
					if subsetSize < 2 || subsetSize > relationCount {
						t.Fatalf("capacity %d recorded invalid DP stage size %d: %+v", capacity, subsetSize, event)
					}
					if event.CandidateCount <= event.Budget || event.Budget <= 0 {
						t.Fatalf("capacity %d recorded invalid retention event: %+v", capacity, event)
					}
					if event.BoundaryGap > event.WorkSpread {
						t.Fatalf("capacity %d boundary gap exceeds candidate spread: %+v", capacity, event)
					}
					summary.totalBoundaryGap = saturatingAdd(summary.totalBoundaryGap, event.BoundaryGap)
					stageSize := subsetSize
					stage := stageSummaries[stageSize]
					stage.events++
					stage.totalBoundaryGap = saturatingAdd(stage.totalBoundaryGap, event.BoundaryGap)
					if event.BoundaryGap > stage.maxBoundaryGap { stage.maxBoundaryGap = event.BoundaryGap }
					if event.WorkSpread > stage.maxWorkSpread { stage.maxWorkSpread = event.WorkSpread }
					stage.totalCandidates += event.CandidateCount
					stage.totalBudget += event.Budget
					stageSummaries[stageSize] = stage
				}
				if len(diagnostics.RetentionEvents) != diagnostics.RetentionBoundaryGapEvents {
					t.Fatalf("capacity %d event count mismatch: retained=%d aggregate=%d",
						capacity, len(diagnostics.RetentionEvents), diagnostics.RetentionBoundaryGapEvents)
				}
				summaries[capacity] = summary
				for stageSize := 2; stageSize <= relationCount; stageSize++ {
					stage := stageSummaries[stageSize]
					if stage.events == 0 { continue }
					t.Logf("profile=%s capacity=%d stage_relations=%d events=%d mean_boundary_gap=%d max_boundary_gap=%d max_work_spread=%d mean_candidates=%d mean_budget=%d",
						profile.name, capacity, stageSize, stage.events,
						stage.totalBoundaryGap/uint64(stage.events), stage.maxBoundaryGap,
						stage.maxWorkSpread, stage.totalCandidates/stage.events,
						stage.totalBudget/stage.events)
				}
				// This fixture collapses to one DP state per subset (see the
				// fixture comment), so the exact optimum is reachable at every
				// capacity and pruning must never discard a state. Regret is the
				// observable guarantee these profiles exercise: no statistics
				// shape may make the planner approximate when the subset DP is
				// already exact.
				if regret != 0 {
					t.Fatalf("profile %s capacity %d introduced regret %d where the subset DP is exact",
						profile.name, capacity, regret)
				}
				if diagnostics.ParetoPrunedCandidates != 0 {
					t.Fatalf("capacity %d pruned an already-exact frontier: %+v", capacity, diagnostics)
				}
				if capacity == 0 && diagnostics.CapacityLimitedEvents != 0 {
					t.Fatalf("adaptive budget unexpectedly reports explicit capacity clamps: %+v", diagnostics)
				}
				t.Logf("profile=%s max_frequency_skew_ratio=%d capacity=%d work=%d oracle=%d regret=%d heuristic=%t peak_candidates=%d capacity_limited=%d",
					profile.name, maxFrequencySkewRatio, capacity, plan.EstimatedWork, oracle.work, regret,
					plan.UsedHeuristic, diagnostics.PeakCandidates, diagnostics.CapacityLimitedEvents)
			}
			for _, capacity := range capacities {
				summary := summaries[capacity]
				t.Logf("profile=%s capacity_summary=%d complete_orders=%d zero_regret=%d/%d total_regret=%d max_regret=%d capacity_limited_events=%d max_work_spread=%d max_boundary_gap=%d boundary_gap_events=%d event_count=%d mean_boundary_gap=%d",
					profile.name, capacity, completeOrders, summary.zeroRegret, 1,
					summary.totalRegret, summary.maxRegret, summary.capacityLimited,
					summary.largestWorkSpread, summary.largestBoundaryGap, summary.boundaryGapEvents,
					summary.retentionEventCount, func() uint64 {
						if summary.retentionEventCount == 0 { return 0 }
						return summary.totalBoundaryGap / uint64(summary.retentionEventCount)
					}())
			}

			// Apply the same stage policy to each statistics profile. This
			// checks whether the policy previously used in topology/seed
			// experiments behaves consistently as NDV and skew evidence changes.
			const fixedCapacity = 32
			fixedDiagnostics := new(joinOrderFrontierDiagnostics)
			fixedPlan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
				relations, predicates, nil, fixedCapacity, fixedDiagnostics)
			if err != nil {
				t.Fatalf("fixed policy: %v", err)
			}
			stagePolicy := map[int]int{2: 8, 3: 16, 4: 24, 5: 32, 6: 48, 7: 64, 8: 64}
			stageDiagnostics := new(joinOrderFrontierDiagnostics)
			stagePlan, err := optimizeInnerJoinOrderWithStageFrontierLimits(
				relations, predicates, nil, 0, stagePolicy, stageDiagnostics)
			if err != nil {
				t.Fatalf("stage policy: %v", err)
			}
			if fixedPlan.EstimatedWork < oracle.work || stagePlan.EstimatedWork < oracle.work ||
				len(fixedPlan.RelationOrder) != relationCount ||
				len(stagePlan.RelationOrder) != relationCount {
				t.Fatalf("invalid profile policy plans: fixed=%d stage=%d oracle=%d fixed_order=%v stage_order=%v",
					fixedPlan.EstimatedWork, stagePlan.EstimatedWork, oracle.work,
					fixedPlan.RelationOrder, stagePlan.RelationOrder)
			}
			fixedRegret := fixedPlan.EstimatedWork - oracle.work
			stageRegret := stagePlan.EstimatedWork - oracle.work
			t.Logf("profile_stage_policy_comparison profile=%s max_frequency_skew_ratio=%d fixed_capacity=%d fixed_regret=%d fixed_candidates=%d fixed_peak=%d stage_policy=%v stage_regret=%d stage_candidates=%d stage_peak=%d stage_capacity_limited=%d",
				profile.name, maxFrequencySkewRatio, fixedCapacity, fixedRegret,
				fixedDiagnostics.CandidatesBeforeRetention, fixedDiagnostics.PeakCandidates,
				stagePolicy, stageRegret, stageDiagnostics.CandidatesBeforeRetention,
				stageDiagnostics.PeakCandidates, stageDiagnostics.CapacityLimitedEvents)
		})
	}
}
