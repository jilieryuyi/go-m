package runtime

import (
	"errors"
	"fmt"
	"math"
	"testing"
)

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

func TestJoinOrderApplyExactResidualDistributionValidation(t *testing.T) {
	raw := map[string]uint64{"hot": 8, "cold": 2}
	tests := []struct {
		name string
		filtered map[string]uint64
		wantRows uint64
		wantOK bool
	}{
		{name: "valid subset", filtered: map[string]uint64{"hot": 5, "cold": 1}, wantRows: 6, wantOK: true},
		{name: "all filtered", filtered: map[string]uint64{}, wantRows: 0, wantOK: true},
		{name: "unknown value", filtered: map[string]uint64{"missing": 1}},
		{name: "zero bucket", filtered: map[string]uint64{"hot": 0}},
		{name: "bucket exceeds raw", filtered: map[string]uint64{"hot": 9}},
		{name: "sum overflow", filtered: map[string]uint64{"hot": ^uint64(0), "cold": 1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rows, buckets, ok := joinOrderApplyExactResidualDistribution(raw, test.filtered)
			if ok != test.wantOK { t.Fatalf("valid=%t, want %t (rows=%d buckets=%v)", ok, test.wantOK, rows, buckets) }
			if !ok { return }
			if rows != test.wantRows { t.Fatalf("rows=%d, want %d", rows, test.wantRows) }
			var sum uint64
			for value, count := range buckets {
				if count == 0 || count > raw[value] { t.Fatalf("invalid retained bucket %q=%d", value, count) }
				sum += count
			}
			if sum != rows { t.Fatalf("bucket sum=%d, rows=%d", sum, rows) }
		})
	}
	if rows, buckets, ok := joinOrderApplyExactResidualDistribution(raw, nil); ok || rows != 0 || buckets != nil {
		t.Fatalf("nil residual distribution accepted: rows=%d buckets=%v ok=%t", rows, buckets, ok)
	}

	overflowRaw := map[string]uint64{"large": ^uint64(0), "extra": 1}
	if rows, buckets, ok := joinOrderApplyExactResidualDistribution(overflowRaw, overflowRaw); ok {
		t.Fatalf("overflowing residual total accepted: rows=%d buckets=%v", rows, buckets)
	}
}

func TestOptimizeInnerJoinOrderUsesValidatedExactResidualDistribution(t *testing.T) {
	makeRelation := func(name string, hot, cold uint64) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name, Rows: hot + cold,
			DistinctKeys: map[string]uint64{"k": 2},
			MaxKeyFrequency: map[string]uint64{"k": maxUint64(hot, cold)},
			KeyFrequencyHistogram: map[string][]uint64{"k": {hot, cold}},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"hot": hot, "cold": cold}},
		}
	}
	filtered := map[string]uint64{"hot": 5, "cold": 1}
	relations := []JoinOrderRelation{makeRelation("left", 8, 2), makeRelation("right", 7, 3)}
	predicates := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		ResidualKeyFrequencyByValue: filtered,
	}}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 6 {
		t.Fatalf("residual exact rows = %v, want [6] (order=%v)", plan.EstimatedRowsAfterStep, plan.RelationOrder)
	}
	if plan.UsedHeuristic { t.Fatalf("validated exact residual distribution unexpectedly used heuristic: %+v", plan) }
	if filtered["hot"] != 5 || filtered["cold"] != 1 { t.Fatalf("optimizer mutated caller residual distribution: %v", filtered) }
}


func TestOptimizeInnerJoinOrderAppliesResidualReductionWithMultiplePredicates(t *testing.T) {
	makeRelation := func(name string, hot, cold uint64) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name, Rows: hot + cold,
			DistinctKeys: map[string]uint64{"a": 2, "b": 2},
			MaxKeyFrequency: map[string]uint64{"a": maxUint64(hot, cold)},
			KeyFrequencyHistogram: map[string][]uint64{"a": {hot, cold}},
			KeyFrequencyByValue: map[string]map[string]uint64{"a": {"hot": hot, "cold": cold}},
		}
	}
	relations := []JoinOrderRelation{makeRelation("left", 8, 2), makeRelation("right", 7, 3)}
	predicates := []JoinOrderPredicate{
		{
			LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "a",
			ResidualKeyFrequencyByValue: map[string]uint64{"hot": 5, "cold": 1},
		},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "b", RightKey: "b"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 3 {
		t.Fatalf("multi-predicate residual estimate = %v, want [3] (order=%v)", plan.EstimatedRowsAfterStep, plan.RelationOrder)
	}
	if !plan.UsedHeuristic {
		t.Fatalf("multi-predicate join should retain heuristic marker: %+v", plan)
	}
}

func TestOptimizeInnerJoinOrderCombinesExactResidualDistributionAndSelectivity(t *testing.T) {
	makeRelation := func(name string, hot, cold uint64) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name, Rows: hot + cold,
			DistinctKeys: map[string]uint64{"k": 2},
			MaxKeyFrequency: map[string]uint64{"k": maxUint64(hot, cold)},
			KeyFrequencyHistogram: map[string][]uint64{"k": {hot, cold}},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"hot": hot, "cold": cold}},
		}
	}
	relations := []JoinOrderRelation{makeRelation("left", 8, 2), makeRelation("right", 7, 3)}
	predicates := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		ResidualKeyFrequencyByValue: map[string]uint64{"hot": 5, "cold": 1},
		ResidualSelectivityNumerator: 1, ResidualSelectivityDenominator: 2,
	}}
	// Both inputs describe the same post-filter row count. Honoring one would
	// silently discard the other, so the combination is rejected rather than
	// guessed at.
	_, err := OptimizeInnerJoinOrder(relations, predicates)
	if !errors.Is(err, ErrJoinOrderResidualSelectivityConflict) {
		t.Fatalf("conflicting residual metadata must be rejected, got %v", err)
	}
}

// A residual distribution the caller cannot honor must not leave the step
// marked exact: the rejected input described a filter the estimate ignores.
func TestOptimizeInnerJoinOrderMarksRejectedResidualDistributionHeuristic(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3, "B": 2}}},
		{Name: "right", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 4, "B": 1}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		// The unfiltered A bucket is 12 rows, so 13 is impossible.
		ResidualKeyFrequencyByValue: map[string]uint64{"A": 13, "B": 1},
	}})
	if err != nil { t.Fatal(err) }
	if !plan.UsedHeuristic {
		t.Fatalf("a rejected residual distribution must downgrade the plan to heuristic: %+v", plan)
	}
	if plan.EstimatedRowsAfterStep[0] != 13 {
		t.Fatalf("unhonored residual input must leave the exact equality estimate: %+v", plan)
	}
}

func TestOptimizeInnerJoinOrderPublishedStatisticsStayWithinCardinality(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "orders", Rows: 120, DistinctKeys: map[string]uint64{"customer": 80, "region": 8}, MaxKeyFrequency: map[string]uint64{"customer": 12, "region": 35}},
		{Name: "customers", Rows: 80, DistinctKeys: map[string]uint64{"id": 80, "region": 8}, MaxKeyFrequency: map[string]uint64{"id": 1, "region": 20}},
		{Name: "regions", Rows: 8, DistinctKeys: map[string]uint64{"id": 8}, MaxKeyFrequency: map[string]uint64{"id": 1}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "customer", RightKey: "id"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "region", RightKey: "region"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "region", RightKey: "id"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != len(relations)-1 ||
		len(plan.EstimatedJoinKeyDistinctAfterStep) != len(relations)-1 ||
		len(plan.EstimatedJoinSkewRatioAfterStep) != len(relations)-1 {
		t.Fatalf("plan statistics have inconsistent lengths: rows=%v ndv=%v skew=%v", plan.EstimatedRowsAfterStep, plan.EstimatedJoinKeyDistinctAfterStep, plan.EstimatedJoinSkewRatioAfterStep)
	}
	for step, rows := range plan.EstimatedRowsAfterStep {
		ndv := plan.EstimatedJoinKeyDistinctAfterStep[step]
		skew := plan.EstimatedJoinSkewRatioAfterStep[step]
		if ndv > rows { t.Errorf("step %d: estimated NDV %d exceeds rows %d", step, ndv, rows) }
		if math.IsNaN(skew) || math.IsInf(skew, 0) || skew < 0 {
			t.Errorf("step %d: invalid skew ratio %v", step, skew)
		}
	}
}


// TestOptimizeInnerJoinOrderGeneratedExactFrequencyStagesAgainstOracle
// checks every intermediate cardinality against an independent value-wise
// product oracle. It varies relation count and skew while allowing the
// optimizer to choose any connected order along the chain.
func TestOptimizeInnerJoinOrderGeneratedExactFrequencyStagesAgainstOracle(t *testing.T) {
	for seed := uint64(1); seed <= 128; seed++ {
		rng := seed
		next := func() uint64 {
			rng = rng*6364136223846793005 + 1442695040888963407
			return rng
		}
		relationCount := 3 + int(next()%5)
		const valueCount = 7
		relations := make([]JoinOrderRelation, relationCount)
		distributions := make([]map[string]uint64, relationCount)
		for relation := range relations {
			distribution := make(map[string]uint64, valueCount)
			var rows, maximum uint64
			for value := 0; value < valueCount; value++ {
				count := 1 + next()%12
				distribution[string(rune('a'+value))] = count
				rows += count
				if count > maximum {
					maximum = count
				}
			}
			distributions[relation] = distribution
			relations[relation] = JoinOrderRelation{
				Name: fmt.Sprintf("seed_%03d_r%02d", seed, relation),
				Rows: rows,
				DistinctKeys: map[string]uint64{"k": valueCount},
				MaxKeyFrequency: map[string]uint64{"k": maximum},
				KeyFrequencyHistogram: map[string][]uint64{"k": func() []uint64 {
					buckets := make([]uint64, 0, valueCount)
					for _, count := range distribution {
						buckets = append(buckets, count)
					}
					return buckets
				}()},
				KeyFrequencyByValue: map[string]map[string]uint64{"k": distribution},
			}
		}
		predicates := make([]JoinOrderPredicate, 0, relationCount-1)
		for relation := 1; relation < relationCount; relation++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: relation - 1, RightRelation: relation,
				LeftKey: "k", RightKey: "k",
			})
		}

		plan, err := OptimizeInnerJoinOrder(relations, predicates)
		if err != nil {
			t.Fatalf("seed %d: optimize: %v", seed, err)
		}
		if len(plan.RelationOrder) != relationCount ||
			len(plan.EstimatedRowsAfterStep) != relationCount-1 {
			t.Fatalf("seed %d: incomplete plan: order=%v rows=%v",
				seed, plan.RelationOrder, plan.EstimatedRowsAfterStep)
		}
		if plan.UsedHeuristic {
			t.Fatalf("seed %d: complete exact distributions fell back to heuristic: %+v", seed, plan)
		}

		// Independently multiply the per-value frequencies in the exact
		// order selected by the optimizer and compare every DP stage.
		for stage := 0; stage < relationCount-1; stage++ {
			prefix := plan.RelationOrder[:stage+2]
			var want uint64
			for value := 0; value < valueCount; value++ {
				key := string(rune('a' + value))
				product := uint64(1)
				for _, relation := range prefix {
					product *= distributions[relation][key]
				}
				want += product
			}
			if got := plan.EstimatedRowsAfterStep[stage]; got != want {
				t.Fatalf("seed %d stage %d order=%v: estimated rows=%d, oracle=%d",
					seed, stage, prefix, got, want)
			}
		}
	}
}

var joinOrderExactDistributionBenchmarkSink uint64

func makeJoinOrderExactDistributionBenchmarkInput(relationCount, valueCount int) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, relationCount)
	for relation := range relations {
		distribution := make(map[string]uint64, valueCount)
		var rows, maximum uint64
		buckets := make([]uint64, 0, valueCount)
		for value := 0; value < valueCount; value++ {
			// Deterministic, non-uniform frequencies make the fixture useful
			// for exercising exact skew propagation rather than uniform NDV.
			count := uint64(1 + (relation*17+value*11+relation*value*3)%23)
			key := fmt.Sprintf("v%02d", value)
			distribution[key] = count
			buckets = append(buckets, count)
			rows += count
			if count > maximum {
				maximum = count
			}
		}
		relations[relation] = JoinOrderRelation{
			Name: fmt.Sprintf("r%02d", relation),
			Rows: rows,
			DistinctKeys: map[string]uint64{"k": uint64(valueCount)},
			MaxKeyFrequency: map[string]uint64{"k": maximum},
			KeyFrequencyHistogram: map[string][]uint64{"k": buckets},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": distribution},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for relation := 1; relation < relationCount; relation++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: relation - 1, RightRelation: relation,
			LeftKey: "k", RightKey: "k",
		})
	}
	return relations, predicates
}

// BenchmarkOptimizeInnerJoinOrderExactFrequencyDistributions measures
// planning with complete skewed value-frequency evidence at increasing graph
// sizes. Fixture construction is excluded from the timed region.
func BenchmarkOptimizeInnerJoinOrderExactFrequencyDistributions(b *testing.B) {
	for _, relationCount := range []int{4, 8, 12} {
		relations, predicates := makeJoinOrderExactDistributionBenchmarkInput(relationCount, 12)
		b.Run(fmt.Sprintf("relations=%d/values=12", relationCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var sink uint64
			for i := 0; i < b.N; i++ {
				plan, err := OptimizeInnerJoinOrder(relations, predicates)
				if err != nil {
					b.Fatal(err)
				}
				if len(plan.EstimatedRowsAfterStep) > 0 {
					sink += plan.EstimatedRowsAfterStep[len(plan.EstimatedRowsAfterStep)-1]
				}
			}
			joinOrderExactDistributionBenchmarkSink = sink
		})
	}
}


// TestOptimizeInnerJoinOrderIncompleteExactFrequencyEvidenceFallsBack verifies
// that partial value-frequency maps are never mistaken for complete exact
// distributions. The optimizer must still produce a deterministic plan using
// its conservative statistics fallback.
func TestOptimizeInnerJoinOrderIncompleteExactFrequencyEvidenceFallsBack(t *testing.T) {
	tests := []struct {
		name string
		left map[string]uint64
		right map[string]uint64
	}{
		{
			name: "missing_left_value",
			left: map[string]uint64{"hot": 9},
			right: map[string]uint64{"hot": 8, "cold": 2},
		},
		{
			name: "missing_right_value",
			left: map[string]uint64{"hot": 9, "cold": 1},
			right: map[string]uint64{"hot": 8},
		},
		{
			name: "unknown_value",
			left: map[string]uint64{"hot": 9, "cold": 1},
			right: map[string]uint64{"hot": 8, "other": 2},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			makeRelation := func(name string, frequencies map[string]uint64) JoinOrderRelation {
				return JoinOrderRelation{
					Name: name,
					Rows: 10,
					DistinctKeys: map[string]uint64{"k": 2},
					MaxKeyFrequency: map[string]uint64{"k": 9},
					KeyFrequencyHistogram: map[string][]uint64{"k": {9, 1}},
					KeyFrequencyByValue: map[string]map[string]uint64{"k": frequencies},
				}
			}
			relations := []JoinOrderRelation{
				makeRelation("left", test.left),
				makeRelation("right", test.right),
			}
			predicates := []JoinOrderPredicate{{
				LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
			}}
			first, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("first optimization: %v", err)
			}
			second, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("repeated optimization: %v", err)
			}
			if !first.UsedHeuristic {
				t.Fatalf("incomplete exact-frequency evidence was accepted without heuristic fallback: %+v", first)
			}
			if first.EstimatedWork != second.EstimatedWork ||
				first.UsedHeuristic != second.UsedHeuristic ||
				fmt.Sprint(first.RelationOrder) != fmt.Sprint(second.RelationOrder) ||
				fmt.Sprint(first.EstimatedRowsAfterStep) != fmt.Sprint(second.EstimatedRowsAfterStep) {
				t.Fatalf("fallback plan is non-deterministic: first=%+v second=%+v", first, second)
			}
		})
	}
}
