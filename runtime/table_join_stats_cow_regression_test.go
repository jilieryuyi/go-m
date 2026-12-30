package runtime

import "testing"

func TestJoinOrderStatsCopyOnWrite(t *testing.T) {
	parent := map[string]uint64{
		"unchanged": 7,
		"changed":   11,
		"zero":      0,
	}

	t.Run("unchanged value keeps shared representation", func(t *testing.T) {
		var current map[string]uint64
		setJoinOrderStatsValue(&current, parent, "unchanged", 7, 0)
		if current != nil {
			t.Fatal("unchanged write allocated a branch map")
		}
		if got := joinOrderStatsValue(current, parent, "unchanged"); got != 7 {
			t.Fatalf("value = %d, want 7", got)
		}
	})

	t.Run("first changed value clones parent", func(t *testing.T) {
		var current map[string]uint64
		setJoinOrderStatsValue(&current, parent, "changed", 5, 0)
		if current == nil {
			t.Fatal("changed write did not allocate a branch map")
		}
		if got := current["changed"]; got != 5 {
			t.Fatalf("branch value = %d, want 5", got)
		}
		if got := parent["changed"]; got != 11 {
			t.Fatalf("parent value mutated to %d, want 11", got)
		}
		if current["unchanged"] != 7 {
			t.Fatalf("cloned map lost unchanged value: %d", current["unchanged"])
		}
	})

	t.Run("branch mutation does not affect parent", func(t *testing.T) {
		var current map[string]uint64
		setJoinOrderStatsValue(&current, parent, "changed", 5, 0)
		setJoinOrderStatsValue(&current, parent, "new", 13, 0)
		if got := parent["new"]; got != 0 {
			t.Fatalf("parent acquired branch key with value %d", got)
		}
		if got := current["new"]; got != 13 {
			t.Fatalf("branch value = %d, want 13", got)
		}
	})

	t.Run("present zero differs from missing key", func(t *testing.T) {
		if !joinOrderStatsHas(nil, parent, "zero") {
			t.Fatal("present zero-valued key reported absent")
		}
		if joinOrderStatsHas(nil, parent, "missing") {
			t.Fatal("missing key reported present")
		}
	})
}
