package runtime

import "testing"

func TestOptimizeInnerJoinOrderUsesJointNDVForCorrelatedEqualities(t *testing.T) {
	const joint = "region\x1fsegment"
	makeRelation := func(name string) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name,
			Rows: 100,
			DistinctKeys: map[string]uint64{
				"region": 10,
				"segment": 10,
				joint: 10, // Both columns are perfectly correlated.
			},
		}
	}
	relations := []JoinOrderRelation{makeRelation("left"), makeRelation("right")}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "region", RightKey: "region"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "segment", RightKey: "segment"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	// Either equality alone estimates 100*100/10 = 1,000 rows.
	// The joint NDV is also 10, so the second equality is correlated and
	// must not apply another independent 1/10 reduction.
	if got, want := plan.EstimatedRowsAfterStep[0], uint64(1000); got != want {
		t.Fatalf("correlated equality estimate = %d, want %d (order %v)", got, want, plan.RelationOrder)
	}
}

func TestOptimizeInnerJoinOrderFallsBackToMarginalNDVWithoutJointStatistics(t *testing.T) {
	makeRelation := func(name string) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name,
			Rows: 100,
			DistinctKeys: map[string]uint64{"region": 10, "segment": 10},
		}
	}
	relations := []JoinOrderRelation{makeRelation("left"), makeRelation("right")}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "region", RightKey: "region"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "segment", RightKey: "segment"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	// Without joint NDV, retain the documented independence prior.
	if got, want := plan.EstimatedRowsAfterStep[0], uint64(100); got != want {
		t.Fatalf("marginal fallback estimate = %d, want %d", got, want)
	}
}


func TestOptimizeInnerJoinOrderUsesJointNDVReductionRatio(t *testing.T) {
	const joint = "region\x1fsegment"
	makeRelation := func(name string) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name,
			Rows: 100,
			DistinctKeys: map[string]uint64{
				"region": 10,
				"segment": 10,
				joint: 50,
			},
		}
	}
	relations := []JoinOrderRelation{makeRelation("left"), makeRelation("right")}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "region", RightKey: "region"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "segment", RightKey: "segment"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	// The first equality gives 1,000 rows. Joint NDV 50 replaces the
	// marginal independence assumption with a 10/50 correction: 200 rows.
	if got, want := plan.EstimatedRowsAfterStep[0], uint64(200); got != want {
		t.Fatalf("partially correlated equality estimate = %d, want %d", got, want)
	}
}


func TestOptimizeInnerJoinOrderJointNDVIsInvariantToPredicateOrder(t *testing.T) {
	const joint = "region\x1fsegment"
	makeRelation := func(name string, jointNDV uint64) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name,
			Rows: 100,
			DistinctKeys: map[string]uint64{
				"region": 10,
				"segment": 10,
				joint: jointNDV,
			},
		}
	}
	relations := []JoinOrderRelation{makeRelation("left", 50), makeRelation("right", 50)}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "region", RightKey: "region"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "segment", RightKey: "segment"},
	}
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	reversed := []JoinOrderPredicate{predicates[1], predicates[0]}
	reordered, err := OptimizeInnerJoinOrder(relations, reversed)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := reordered.EstimatedRowsAfterStep[0], baseline.EstimatedRowsAfterStep[0]; got != want {
		t.Fatalf("reversing predicates changed joint-NDV estimate: got %d, want %d", got, want)
	}
	if got, want := reordered.EstimatedRowsAfterStep[0], uint64(200); got != want {
		t.Fatalf("reordered joint-NDV estimate = %d, want %d", got, want)
	}
}


func TestOptimizeInnerJoinOrderDoesNotReuseSourceJointNDVAfterPrefixJoin(t *testing.T) {
	makeRelation := func(name string, keys map[string]uint64) JoinOrderRelation {
		return JoinOrderRelation{Name: name, Rows: 100, DistinctKeys: keys}
	}
	const joint = "region\x1fsegment"
	relations := []JoinOrderRelation{
		makeRelation("a", map[string]uint64{"id": 100}),
		makeRelation("b", map[string]uint64{"id": 100, "region": 10, "segment": 10, joint: 50}),
		makeRelation("c", map[string]uint64{"region": 10, "segment": 10, joint: 50}),
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "region", RightKey: "region"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "segment", RightKey: "segment"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.EstimatedRowsAfterStep) != 2 {
		t.Fatalf("expected two join steps, got %v", plan.EstimatedRowsAfterStep)
	}
	// The source joint NDV for b is no longer guaranteed to describe b's
	// surviving rows after joining a. The second transition must therefore
	// retain the marginal fallback (1/10 for the additional equality).
	if got, want := plan.EstimatedRowsAfterStep[1], uint64(100); got != want {
		t.Fatalf("multi-stage estimate reused stale joint NDV: got %d, want %d (order %v)", got, want, plan.RelationOrder)
	}
}


func TestOptimizeInnerJoinOrderRejectsJointNDVWhenCandidateColumnsRepeatNonAdjacent(t *testing.T) {
	const priorJoint = "a\\x1fb\\x1fc"
	const candidateJoint = "x\\x1fy\\x1fx"
	makePrior := func() JoinOrderRelation {
		return JoinOrderRelation{
			Name: "prior",
			Rows: 100,
			DistinctKeys: map[string]uint64{
				"a": 10, "b": 10, "c": 10, priorJoint: 100,
			},
		}
	}
	makeCandidate := func() JoinOrderRelation {
		return JoinOrderRelation{
			Name: "candidate",
			Rows: 100,
			DistinctKeys: map[string]uint64{
				"x": 10, "y": 10, candidateJoint: 100,
			},
		}
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "x"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "b", RightKey: "y"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "c", RightKey: "x"},
	}
	plan, err := OptimizeInnerJoinOrder([]JoinOrderRelation{makePrior(), makeCandidate()}, predicates)
	if err != nil { t.Fatal(err) }
	// The repeated candidate column is deliberately non-adjacent after sorting
	// by prefix-side key. Composite NDV cannot describe this non-bijective
	// column pairing, so retain both marginal equality filters (1000 / 10 / 10).
	if got, want := plan.EstimatedRowsAfterStep[0], uint64(10); got != want {
		t.Fatalf("repeated candidate column incorrectly used joint NDV: got %d, want %d (order %v)", got, want, plan.RelationOrder)
	}
}
