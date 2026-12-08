package runtime

import "testing"

func TestOptimizeInnerJoinOrderExactHotKeyDistribution(t *testing.T) {
	relations := []JoinOrderRelation{
		{
			Name: "left", Rows: 100,
			DistinctKeys: map[string]uint64{"k": 2},
			MaxKeyFrequency: map[string]uint64{"k": 90},
			KeyFrequencyHistogram: map[string][]uint64{"k": {90, 10}},
			KeyFrequencyByValue: map[string]map[string]uint64{
				"k": {"hot": 90, "cold": 10},
			},
		},
		{
			Name: "right", Rows: 100,
			DistinctKeys: map[string]uint64{"k": 2},
			MaxKeyFrequency: map[string]uint64{"k": 80},
			KeyFrequencyHistogram: map[string][]uint64{"k": {80, 20}},
			KeyFrequencyByValue: map[string]map[string]uint64{
				"k": {"hot": 80, "cold": 20},
			},
		},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
	}

	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.RelationOrder) != 2 || len(plan.EstimatedRowsAfterStep) != 1 ||
		len(plan.EstimatedJoinKeyDistinctAfterStep) != 1 ||
		len(plan.EstimatedJoinSkewRatioAfterStep) != 1 {
		t.Fatalf("incomplete exact-frequency plan: %+v", plan)
	}
	// The exact output is 90*80 + 10*20. A uniform NDV estimate would
	// incorrectly produce 5,000 rows for this same two-value key.
	if got, want := plan.EstimatedRowsAfterStep[0], uint64(7400); got != want {
		t.Fatalf("estimated join rows = %d, want exact hot-key result %d", got, want)
	}
	if got, want := plan.EstimatedJoinKeyDistinctAfterStep[0], uint64(2); got != want {
		t.Fatalf("estimated joined NDV = %d, want %d", got, want)
	}
	// The larger output bucket has 7,200 rows; the average bucket has 3,700.
	ratio := plan.EstimatedJoinSkewRatioAfterStep[0]
	if ratio < 1.94 || ratio > 1.95 {
		t.Fatalf("estimated hot-key skew ratio = %.6f, want approximately 7200/3700", ratio)
	}
	if plan.UsedHeuristic {
		t.Fatalf("complete exact frequency evidence should not require heuristic fallback: %+v", plan)
	}
}

func TestJoinOrderExactFrequencyJoinRejectsIncompleteAndOverflowingEvidence(t *testing.T) {
	tests := []struct {
		name string
		left map[string]uint64
		leftRows uint64
		right map[string]uint64
		rightRows uint64
	}{
		{
			name: "incomplete left coverage",
			left: map[string]uint64{"hot": 4}, leftRows: 5,
			right: map[string]uint64{"hot": 3, "cold": 2}, rightRows: 5,
		},
		{
			name: "incomplete right coverage",
			left: map[string]uint64{"hot": 3, "cold": 2}, leftRows: 5,
			right: map[string]uint64{"hot": 4}, rightRows: 5,
		},
		{
			name: "zero bucket",
			left: map[string]uint64{"hot": 5, "cold": 0}, leftRows: 5,
			right: map[string]uint64{"hot": 5}, rightRows: 5,
		},
		{
			name: "bucket total overflow",
			left: map[string]uint64{"a": ^uint64(0), "b": 1}, leftRows: ^uint64(0),
			right: map[string]uint64{"a": 1}, rightRows: 1,
		},
		{
			name: "match product overflow",
			left: map[string]uint64{"hot": ^uint64(0)}, leftRows: ^uint64(0),
			right: map[string]uint64{"hot": 2}, rightRows: 2,
		},
		{
			name: "output sum overflow",
			left: map[string]uint64{"a": ^uint64(0)/2, "b": ^uint64(0)/2, "unmatched": 1}, leftRows: ^uint64(0),
			right: map[string]uint64{"a": 2, "b": 2}, rightRows: 4,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if rows, buckets, ok := joinOrderExactFrequencyJoin(
				test.left, test.leftRows, test.right, test.rightRows); ok {
				t.Fatalf("invalid exact evidence was accepted: rows=%d buckets=%v", rows, buckets)
			}
		})
	}
}

func TestJoinOrderExactFrequencyJoinPreservesDisjointAndEmptyResults(t *testing.T) {
	rows, buckets, ok := joinOrderExactFrequencyJoin(
		map[string]uint64{"left": 3}, 3,
		map[string]uint64{"right": 4}, 4,
	)
	if !ok || rows != 0 || len(buckets) != 0 {
		t.Fatalf("disjoint exact join = rows:%d buckets:%v ok:%t, want empty exact result", rows, buckets, ok)
	}

	rows, buckets, ok = joinOrderExactFrequencyJoin(
		map[string]uint64{}, 0,
		map[string]uint64{"right": 4}, 4,
	)
	if !ok || rows != 0 || len(buckets) != 0 {
		t.Fatalf("empty-input exact join = rows:%d buckets:%v ok:%t, want empty exact result", rows, buckets, ok)
	}
}

func TestOptimizeInnerJoinOrderPropagatesExactHotKeyDistributionAcrossStages(t *testing.T) {
	makeRelation := func(name string, hot, cold uint64) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name, Rows: hot + cold,
			DistinctKeys: map[string]uint64{"k": 2},
			MaxKeyFrequency: map[string]uint64{"k": maxUint64(hot, cold)},
			KeyFrequencyHistogram: map[string][]uint64{"k": {hot, cold}},
			KeyFrequencyByValue: map[string]map[string]uint64{
				"k": {"hot": hot, "cold": cold},
			},
		}
	}
	relations := []JoinOrderRelation{
		makeRelation("a", 90, 10),
		makeRelation("b", 80, 20),
		makeRelation("c", 50, 50),
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.RelationOrder) != 3 || len(plan.EstimatedRowsAfterStep) != 2 ||
		len(plan.EstimatedJoinSkewRatioAfterStep) != 2 {
		t.Fatalf("incomplete multi-stage plan: %+v", plan)
	}
	// The first equality join produces buckets 7,200 and 200. Joining the
	// third relation's 50/50 distribution must reuse those exact buckets:
	// 7,200*50 + 200*50 = 370,000.
	if got, want := plan.EstimatedRowsAfterStep[1], uint64(370000); got != want {
		t.Fatalf("second-stage rows = %d, want exact propagated result %d (order %v)",
			got, want, plan.RelationOrder)
	}
	if plan.UsedHeuristic {
		t.Fatalf("complete exact distributions should remain exact across both stages: %+v", plan)
	}
	ratio := plan.EstimatedJoinSkewRatioAfterStep[1]
	if ratio < 1.94 || ratio > 1.95 {
		t.Fatalf("second-stage skew ratio = %.6f, want approximately 360000/185000", ratio)
	}
}

func TestOptimizeInnerJoinOrderExactCompositeHotKeyDistribution(t *testing.T) {
	const separator = "\x1f"
	leftKey := "country" + separator + "segment"
	rightKey := "region" + separator + "tier"
	relations := []JoinOrderRelation{
		{
			Name: "left", Rows: 100,
			DistinctKeys: map[string]uint64{leftKey: 2},
			MaxKeyFrequency: map[string]uint64{leftKey: 90},
			KeyFrequencyHistogram: map[string][]uint64{leftKey: {90, 10}},
			KeyFrequencyByValue: map[string]map[string]uint64{
				leftKey: {"US" + separator + "retail": 90, "US" + separator + "wholesale": 10},
			},
		},
		{
			Name: "right", Rows: 100,
			DistinctKeys: map[string]uint64{rightKey: 2},
			MaxKeyFrequency: map[string]uint64{rightKey: 80},
			KeyFrequencyHistogram: map[string][]uint64{rightKey: {80, 20}},
			KeyFrequencyByValue: map[string]map[string]uint64{
				rightKey: {"US" + separator + "retail": 80, "US" + separator + "wholesale": 20},
			},
		},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1,
			LeftKeys: []string{"country", "segment"},
			RightKeys: []string{"region", "tier"}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := plan.EstimatedRowsAfterStep[0], uint64(7400); got != want {
		t.Fatalf("composite-key exact join rows = %d, want %d", got, want)
	}
	if got, want := plan.EstimatedJoinKeyDistinctAfterStep[0], uint64(2); got != want {
		t.Fatalf("composite-key joined NDV = %d, want %d", got, want)
	}
	if plan.UsedHeuristic {
		t.Fatalf("complete composite-key frequency evidence should not require heuristic fallback: %+v", plan)
	}
}
