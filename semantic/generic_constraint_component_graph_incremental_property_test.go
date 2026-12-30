package semantic

import (
	"math/rand"
	"reflect"
	"testing"
)

// This differential test keeps the incremental cache warm before each edge
// insertion and compares it with a cold full SCC/condensation rebuild.
func TestIncrementalComponentGraphMatchesFullRebuildAcrossInsertionSequences(t *testing.T) {
	rng := rand.New(rand.NewSource(0x4d2))
	for trial := 0; trial < 80; trial++ {
		constraints := NewGenericConstraintSet()
		// Seed every vertex so later insertions exercise the cached-known-node path.
		for vertex := 0; vertex < 8; vertex++ {
			name := string(rune('A' + vertex))
			if err := constraints.AddSubtypeRelation(name, name+"Seed"); err != nil { t.Fatal(err) }
		}
		for step := 0; step < 35; step++ {
			_ = constraints.RelationComponentGraph()
			from := string(rune('A' + rng.Intn(8)))
			to := string(rune('A' + rng.Intn(8)))
			if from == to { continue }
			if err := constraints.AddSubtypeRelation(from, to); err != nil {
				t.Fatalf("trial %d step %d: AddSubtypeRelation(%q, %q): %v", trial, step, from, to, err)
			}
			incremental := constraints.RelationComponentGraph()
			cold := constraints.Clone().RelationComponentGraph()
			if !reflect.DeepEqual(incremental, cold) {
				t.Fatalf("trial %d step %d: incremental graph differs from full rebuild\nincremental: %#v\nfull: %#v", trial, step, incremental, cold)
			}
		}
	}
}
