package runtime

import "testing"

func TestJoinOrderValueFrequencyForJoinedKeysOwnership(t *testing.T) {
	input := map[string]uint64{"alice": 6, "bob": 4}
	got := joinOrderValueFrequencyForJoinedKeys("left:customer", "right:customer", input)
	if len(got) != 2 {
		t.Fatalf("joined distribution map count = %d, want 2", len(got))
	}
	left := got["left:customer"]
	right := got["right:customer"]
	if left == nil || right == nil {
		t.Fatal("both joined key IDs must retain the exact distribution")
	}
	if left["alice"] != 6 || left["bob"] != 4 {
		t.Fatalf("left buckets = %v", left)
	}
	if right["alice"] != 6 || right["bob"] != 4 {
		t.Fatalf("right buckets = %v", right)
	}

	// The source is caller-owned. Mutating the derived distribution must not
	// mutate the input relation's statistics.
	left["alice"] = 99
	if input["alice"] != 6 {
		t.Fatalf("derived mutation leaked into source: %v", input)
	}

	// The two key IDs intentionally share one immutable bucket map. This
	// avoids duplicating identical exact distributions in each DP state.
	if right["alice"] != 99 {
		t.Fatalf("joined key IDs no longer share their bucket map: %v", right)
	}
}

func TestJoinOrderValueFrequencyForJoinedKeysEmpty(t *testing.T) {
	if got := joinOrderValueFrequencyForJoinedKeys("left", "right", nil); got != nil {
		t.Fatalf("nil distribution returned non-nil map: %v", got)
	}
	if got := joinOrderValueFrequencyForJoinedKeys("left", "right", map[string]uint64{}); got != nil {
		t.Fatalf("empty distribution returned non-nil map: %v", got)
	}
}

func TestJoinOrderValueFrequencySiblingResultsAreIndependent(t *testing.T) {
	source := map[string]uint64{"hot": 8, "cold": 2}
	leftBranch := joinOrderValueFrequencyForJoinedKeys("a:k", "b:k", source)
	rightBranch := joinOrderValueFrequencyForJoinedKeys("a:k", "c:k", source)

	if leftBranch["a:k"] == nil || rightBranch["a:k"] == nil {
		t.Fatal("both sibling branches must retain their own exact distribution")
	}
	if &leftBranch["a:k"] == &rightBranch["a:k"] {
		t.Fatal("unexpected address comparison")
	}
	leftBranch["a:k"] = map[string]uint64{"hot": 1}
	if got := rightBranch["a:k"]["hot"]; got != 8 {
		t.Fatalf("left branch outer-map replacement leaked into right branch: %d", got)
	}
	if got := source["hot"]; got != 8 {
		t.Fatalf("branch mutation leaked into source distribution: %d", got)
	}
}

func TestOptimizeInnerJoinOrderDoesNotMutateExactInputHistogramsAcrossBranches(t *testing.T) {
	makeRelation := func(name string, hot, cold uint64) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name,
			Rows: hot + cold,
			DistinctKeys: map[string]uint64{"k": 2},
			MaxKeyFrequency: map[string]uint64{"k": maxUint64(hot, cold)},
			KeyFrequencyHistogram: map[string][]uint64{"k": {hot, cold}},
			KeyFrequencyByValue: map[string]map[string]uint64{
				"k": {"hot": hot, "cold": cold},
			},
		}
	}
	relations := []JoinOrderRelation{
		makeRelation("a", 8, 2),
		makeRelation("b", 7, 3),
		makeRelation("c", 6, 4),
		makeRelation("d", 5, 5),
	}
	before := make([]map[string]map[string]uint64, len(relations))
	for i := range relations {
		before[i] = make(map[string]map[string]uint64, len(relations[i].KeyFrequencyByValue))
		for key, buckets := range relations[i].KeyFrequencyByValue {
			before[i][key] = cloneJoinValueFrequencyBuckets(buckets)
		}
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 2, RightRelation: 3, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 3, RightRelation: 0, LeftKey: "k", RightKey: "k"},
	}
	first, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	second, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.RelationOrder) != len(relations) || len(second.RelationOrder) != len(relations) {
		t.Fatalf("incomplete cyclic-join plans: first=%+v second=%+v", first, second)
	}
	if len(first.RelationOrder) != len(second.RelationOrder) {
		t.Fatalf("repeated optimization changed order length: %v vs %v", first.RelationOrder, second.RelationOrder)
	}
	for i := range first.RelationOrder {
		if first.RelationOrder[i] != second.RelationOrder[i] {
			t.Fatalf("repeated optimization is nondeterministic: %v vs %v", first.RelationOrder, second.RelationOrder)
		}
	}
	for i := range relations {
		for key, expected := range before[i] {
			actual := relations[i].KeyFrequencyByValue[key]
			if len(actual) != len(expected) {
				t.Fatalf("relation %s histogram %q changed size: got %v want %v", relations[i].Name, key, actual, expected)
			}
			for value, count := range expected {
				if actual[value] != count {
					t.Fatalf("relation %s histogram %q mutated at %q: got %d want %d",
						relations[i].Name, key, value, actual[value], count)
				}
			}
		}
	}
}
