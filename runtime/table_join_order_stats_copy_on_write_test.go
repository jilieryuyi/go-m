package runtime

import "testing"

func TestJoinOrderStatsCopyOnWriteSharesUnchangedAndIsolatesWrites(t *testing.T) {
	parent := map[string]uint64{"customer": 80, "region": 12}

	var unchanged map[string]uint64
	setJoinOrderStatsValue(&unchanged, parent, "customer", 80, 1)
	if unchanged != nil {
		t.Fatal("unchanged inherited value should keep the branch map nil")
	}
	if got := joinOrderStatsValue(unchanged, parent, "customer"); got != 80 {
		t.Fatalf("inherited value = %d, want 80", got)
	}

	var changed map[string]uint64
	setJoinOrderStatsValue(&changed, parent, "customer", 7, 1)
	if changed == nil {
		t.Fatal("changed inherited value must create a branch-owned map")
	}
	if got := changed["customer"]; got != 7 {
		t.Fatalf("branch value = %d, want 7", got)
	}
	if got := parent["customer"]; got != 80 {
		t.Fatalf("parent value mutated to %d, want 80", got)
	}
	if got := changed["region"]; got != 12 {
		t.Fatalf("copy-on-write lost unrelated parent value: got %d, want 12", got)
	}

	setJoinOrderStatsValue(&changed, parent, "new-key", 3, 1)
	if got := changed["new-key"]; got != 3 {
		t.Fatalf("branch-local value = %d, want 3", got)
	}
	if _, exists := parent["new-key"]; exists {
		t.Fatal("branch-local insertion mutated parent map")
	}
}

func TestJoinOrderStatsCopyOnWriteDistinguishesMissingFromZero(t *testing.T) {
	parent := map[string]uint64{"present-zero": 0}
	var branch map[string]uint64
	setJoinOrderStatsValue(&branch, parent, "present-zero", 0, 0)
	if branch != nil {
		t.Fatal("present zero value should remain shared")
	}
	setJoinOrderStatsValue(&branch, parent, "missing", 0, 0)
	if branch == nil {
		t.Fatal("inserting a missing zero value must create a branch map")
	}
	if _, exists := branch["missing"]; !exists {
		t.Fatal("missing zero value was not inserted")
	}
	if _, exists := parent["missing"]; exists {
		t.Fatal("parent map was mutated")
	}
}

func BenchmarkJoinOrderStatsCopyOnWrite(b *testing.B) {
	parent := make(map[string]uint64, 256)
	for i := 0; i < 256; i++ {
		parent[string(rune(i+1))] = uint64(i + 1)
	}
	b.Run("unchanged_shared", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var branch map[string]uint64
			setJoinOrderStatsValue(&branch, parent, string(rune(1)), 1, 1)
			if branch != nil { b.Fatal("unchanged branch unexpectedly copied") }
		}
	})
	b.Run("changed_copy", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var branch map[string]uint64
			setJoinOrderStatsValue(&branch, parent, string(rune(1)), 2, 1)
			if branch[string(rune(1))] != 2 { b.Fatal("branch write was not applied") }
		}
	})
	b.Run("eager_copy_reference", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			branch := cloneJoinDistinctCapacity(parent, 1)
			branch[string(rune(1))] = 2
		}
	})
}
