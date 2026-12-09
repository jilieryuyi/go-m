package runtime

import "testing"

func TestOptimizeInnerJoinOrderReportsStatisticsEvidence(t *testing.T) {
	relations := []JoinOrderRelation{
		{
			Name: "a", Rows: 4,
			DistinctKeys: map[string]uint64{"k": 2},
			MaxKeyFrequency: map[string]uint64{"k": 3},
			KeyFrequencyHistogram: map[string][]uint64{"k": {3, 1}},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"x": 3, "y": 1}},
		},
		{
			Name: "b", Rows: 3,
			DistinctKeys: map[string]uint64{"k": 2},
			MaxKeyFrequency: map[string]uint64{"k": 2},
			KeyFrequencyHistogram: map[string][]uint64{"k": {2, 1}},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"x": 2, "z": 1}},
		},
		{
			Name: "c", Rows: 5,
			DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"x": 4, "z": 1}},
		},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.StatisticsEvidence) != len(predicates) {
		t.Fatalf("evidence count=%d, want %d", len(plan.StatisticsEvidence), len(predicates))
	}
	first := plan.StatisticsEvidence[0]
	if first.PredicateIndex != 0 || first.LeftConfidence != JoinStatisticsExact ||
		first.RightConfidence != JoinStatisticsExact || !first.ExactJoinEligible {
		t.Fatalf("first predicate evidence = %+v, want exact inputs", first)
	}
	second := plan.StatisticsEvidence[1]
	if second.PredicateIndex != 1 || second.LeftConfidence != JoinStatisticsExact ||
		second.RightConfidence != JoinStatisticsExact || !second.ExactJoinEligible {
		t.Fatalf("second predicate evidence = %+v, want exact base inputs", second)
	}
	if first.Reason == "" || second.Reason == "" {
		t.Fatal("evidence must explain its classification")
	}
	if first.LeftRows != 4 || first.LeftCoveredRows != 4 || first.LeftDistinctKeys != 2 ||
		first.LeftCoverageBasisPoints != 10000 ||
		first.RightRows != 3 || first.RightCoveredRows != 3 || first.RightDistinctKeys != 2 ||
		first.RightCoverageBasisPoints != 10000 {
		t.Fatalf("exact evidence coverage = %+v", first)
	}
	if second.LeftRows != 3 || second.LeftCoveredRows != 3 || second.LeftDistinctKeys != 2 ||
		second.RightRows != 5 || second.RightCoveredRows != 5 || second.RightDistinctKeys != 2 {
		t.Fatalf("second predicate coverage = %+v", second)
	}
}

func TestOptimizeInnerJoinOrderDowngradesConflictingAndMissingEvidence(t *testing.T) {
	relations := []JoinOrderRelation{
		{
			Name: "a", Rows: 4,
			DistinctKeys: map[string]uint64{"k": 9},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"x": 3, "y": 1}},
		},
		{Name: "b", Rows: 7},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.StatisticsEvidence) != 1 {
		t.Fatalf("evidence = %+v", plan.StatisticsEvidence)
	}
	evidence := plan.StatisticsEvidence[0]
	if evidence.LeftConfidence != JoinStatisticsEstimated ||
		evidence.RightConfidence != JoinStatisticsUnavailable || evidence.ExactJoinEligible {
		t.Fatalf("conflicting/missing statistics were promoted: %+v", evidence)
	}
	if evidence.LeftRows != 4 || evidence.LeftCoveredRows != 4 || evidence.LeftDistinctKeys != 2 ||
		evidence.LeftCoverageBasisPoints != 10000 {
		t.Fatalf("estimated evidence lost its observed coverage: %+v", evidence)
	}
	if evidence.RightRows != 7 || evidence.RightCoveredRows != 0 || evidence.RightDistinctKeys != 0 ||
		evidence.RightCoverageBasisPoints != 0 {
		t.Fatalf("unavailable evidence has unexpected coverage: %+v", evidence)
	}
	if !plan.UsedHeuristic {
		t.Fatalf("missing exact statistics must be visible as heuristic planning: %+v", plan)
	}
}

func TestOptimizeInnerJoinOrderDoesNotLabelResidualAsExactJoin(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 2, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"x": 2}}},
		{Name: "b", Rows: 2, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"x": 2}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k", ResidualSelectivityNumerator: 1, ResidualSelectivityDenominator: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	evidence := plan.StatisticsEvidence[0]
	if evidence.LeftConfidence != JoinStatisticsExact || evidence.RightConfidence != JoinStatisticsExact ||
		evidence.ExactJoinEligible {
		t.Fatalf("residual predicate incorrectly marked exact: %+v", evidence)
	}
}


func TestOptimizeInnerJoinOrderReportsPartialFrequencyCoverageBasisPoints(t *testing.T) {
	relations := []JoinOrderRelation{
		{
			Name: "partial", Rows: 10,
			KeyFrequencyByValue: map[string]map[string]uint64{"id": {"a": 3, "b": 2}},
		},
		{Name: "without_stats", Rows: 10},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.StatisticsEvidence) != 1 {
		t.Fatalf("statistics evidence length=%d, want 1", len(plan.StatisticsEvidence))
	}
	evidence := plan.StatisticsEvidence[0]
	if evidence.LeftConfidence != JoinStatisticsEstimated ||
		evidence.LeftCoveredRows != 5 || evidence.LeftRows != 10 ||
		evidence.LeftCoverageBasisPoints != 5000 {
		t.Fatalf("partial frequency coverage not reported as 50%%: %+v", evidence)
	}
	if evidence.RightConfidence != JoinStatisticsUnavailable ||
		evidence.RightCoverageBasisPoints != 0 {
		t.Fatalf("missing frequency coverage should be 0%%: %+v", evidence)
	}

	partialBoth, err := OptimizeInnerJoinOrder([]JoinOrderRelation{
		{Name: "left_partial", Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{"id": {"a": 3, "b": 2}}},
		{Name: "right_partial", Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{"id": {"a": 4, "b": 3}}},
	}, []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(partialBoth.EvidenceCoverageBasisPointsAfterStep) != 1 ||
		partialBoth.EvidenceCoverageBasisPointsAfterStep[0] != 5000 {
		t.Fatalf("step coverage=%v, want [5000] (minimum of 50%% and 70%%)",
			partialBoth.EvidenceCoverageBasisPointsAfterStep)
	}
}


func TestOptimizeInnerJoinOrderMaterializesPerStepEvidenceCoverage(t *testing.T) {
	exact := func(name string) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name, Rows: 4,
			DistinctKeys: map[string]uint64{"id": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"id": {"a": 2, "b": 2}},
		}
	}
	relations := []JoinOrderRelation{exact("a"), exact("b"), exact("c")}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "id", RightKey: "id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.EvidenceCoverageBasisPointsAfterStep) != 2 {
		t.Fatalf("per-step coverage length=%d, want 2: %v",
			len(plan.EvidenceCoverageBasisPointsAfterStep), plan.EvidenceCoverageBasisPointsAfterStep)
	}
	for step, coverage := range plan.EvidenceCoverageBasisPointsAfterStep {
		if coverage != 10000 {
			t.Fatalf("step %d coverage=%d bp, want 10000: plan=%+v", step, coverage, plan)
		}
	}
}
