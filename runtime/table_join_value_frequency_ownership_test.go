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
