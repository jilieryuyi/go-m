package runtime

import "testing"

func TestJoinOrderStatsCopyOnWriteIsolation(t *testing.T) {
	parent := map[string]uint64{"a": 10, "b": 20}

	t.Run("unchanged value keeps sharing", func(t *testing.T) {
		var branch map[string]uint64
		setJoinOrderStatsValue(&branch, parent, "a", 10, 0)
		if branch != nil {
			t.Fatal("unchanged write must not allocate a branch map")
		}
		if got := joinOrderStatsValue(branch, parent, "b"); got != 20 {
			t.Fatalf("shared read = %d, want 20", got)
		}
	})

	t.Run("first mutation clones and isolates", func(t *testing.T) {
		var branch map[string]uint64
		setJoinOrderStatsValue(&branch, parent, "a", 11, 0)
		if branch == nil {
			t.Fatal("changed value must create a branch-owned map")
		}
		if got := parent["a"]; got != 10 {
			t.Fatalf("parent mutated to %d, want 10", got)
		}
		if got := branch["a"]; got != 11 {
			t.Fatalf("branch value = %d, want 11", got)
		}
		branch["b"] = 21
		if got := parent["b"]; got != 20 {
			t.Fatalf("branch mutation leaked into parent: %d", got)
		}
	})

	t.Run("siblings remain independent", func(t *testing.T) {
		var left, right map[string]uint64
		setJoinOrderStatsValue(&left, parent, "a", 11, 0)
		setJoinOrderStatsValue(&right, parent, "b", 22, 0)
		if left["a"] != 11 || left["b"] != 20 {
			t.Fatalf("left branch = %v", left)
		}
		if right["a"] != 10 || right["b"] != 22 {
			t.Fatalf("right branch = %v", right)
		}
		if parent["a"] != 10 || parent["b"] != 20 {
			t.Fatalf("parent changed: %v", parent)
		}
	})

	t.Run("present zero differs from absent", func(t *testing.T) {
		var branch map[string]uint64
		setJoinOrderStatsValue(&branch, parent, "new", 0, 0)
		if branch == nil {
			t.Fatal("inserting an absent zero must still create an owned map")
		}
		if !joinOrderStatsHas(branch, parent, "new") {
			t.Fatal("inserted zero key must remain present")
		}
		if joinOrderStatsHas(nil, parent, "new") {
			t.Fatal("absent parent key must remain absent")
		}
	})
}

func TestJoinOrderStatsCopyOnWriteCapacityHint(t *testing.T) {
	parent := map[string]uint64{"a": 1, "b": 2}
	var branch map[string]uint64
	setJoinOrderStatsValue(&branch, parent, "a", 3, 4)
	for i := 0; i < 4; i++ {
		branch[string(rune('c'+i))] = uint64(i + 4)
	}
	if len(branch) != len(parent)+4 {
		t.Fatalf("branch length = %d, want %d", len(branch), len(parent)+4)
	}
	if parent["a"] != 1 || len(parent) != 2 {
		t.Fatalf("capacity-hinted copy mutated parent: %v", parent)
	}
}

func BenchmarkJoinOrderStatsCopyOnWrite(b *testing.B) {
	parent := map[string]uint64{
		"customer": 1200,
		"region": 40,
		"product": 900,
		"channel": 8,
		"currency": 5,
		"segment": 16,
	}
	b.Run("unchanged_shared", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var branch map[string]uint64
			setJoinOrderStatsValue(&branch, parent, "customer", 1200, 0)
			if branch != nil {
				b.Fatal("unexpected copy")
			}
		}
	})
	b.Run("changed_branch_copy_default_capacity", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var branch map[string]uint64
			setJoinOrderStatsValue(&branch, parent, "customer", 1201, 0)
			for key, value := range map[string]uint64{"new_a": 1, "new_b": 2, "new_c": 3, "new_d": 4} {
				branch[key] = value
			}
			if len(branch) != len(parent)+4 {
				b.Fatal("incomplete branch copy")
			}
		}
	})
	b.Run("changed_branch_copy_reserved_capacity", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var branch map[string]uint64
			setJoinOrderStatsValue(&branch, parent, "customer", 1201, 4)
			branch["new_a"] = 1
			branch["new_b"] = 2
			branch["new_c"] = 3
			branch["new_d"] = 4
			if len(branch) != len(parent)+4 {
				b.Fatal("incomplete branch copy")
			}
		}
	})
}
