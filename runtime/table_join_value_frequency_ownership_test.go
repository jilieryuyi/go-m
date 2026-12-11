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

	// The exact distribution is freshly produced by the join-frequency
	// calculation and transferred to the DP state. The helper deliberately
	// shares that owned map between equivalent key identities; callers must
	// treat the nested bucket map as immutable after transfer.
	left["alice"] = 99
	if input["alice"] != 99 {
		t.Fatalf("transferred distribution no longer aliases its source: %v", input)
	}
	if right["alice"] != 99 {
		t.Fatalf("joined key IDs no longer share their bucket map: %v", right)
	}
}

func TestJoinOrderValueFrequencyForJoinedKeysReservesAllEqualityAliases(t *testing.T) {
	distribution := map[string]uint64{"north": 12, "south": 8}
	got := joinOrderValueFrequencyForJoinedKeys("a:k", "b:k", distribution, 3)
	if len(got) != 2 {
		t.Fatalf("initial joined key identity count = %d, want 2", len(got))
	}
	ids := []string{"a:k", "b:k", "c:k", "d:k", "e:k", "f:k", "g:k", "h:k"}
	for _, id := range ids[2:] {
		got[id] = distribution
	}
	if len(got) != len(ids) {
		t.Fatalf("joined key identity count = %d, want %d", len(got), len(ids))
	}
	for _, id := range ids {
		if got[id] == nil {
			t.Fatalf("missing exact distribution for key identity %q", id)
		}
	}
	got[ids[0]]["north"] = 99
	for _, id := range ids[1:] {
		if got[id]["north"] != 99 {
			t.Fatalf("key identity %q lost shared exact distribution", id)
		}
	}
}

func BenchmarkJoinOrderValueFrequencyForJoinedKeys(b *testing.B) {
	distribution := map[string]uint64{"north": 12, "south": 8, "east": 4, "west": 3}
	for _, reserved := range []bool{false, true} {
		name := "unreserved"
		extraPairs := 0
		if reserved {
			name = "reserved"
			extraPairs = 7
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				got := joinOrderValueFrequencyForJoinedKeys("a:k", "b:k", distribution, extraPairs)
				for keyIndex := 0; keyIndex < 7; keyIndex++ {
					left := string(rune('c' + keyIndex*2))
					right := string(rune('d' + keyIndex*2))
					got[left+":k"] = distribution
					got[right+":k"] = distribution
				}
				if len(got) != 16 {
					b.Fatalf("key identity count = %d, want 16", len(got))
				}
			}
		})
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
