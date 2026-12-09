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
