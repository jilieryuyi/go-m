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
