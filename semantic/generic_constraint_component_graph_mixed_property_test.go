package semantic

import (
	"math/rand"
	"reflect"
	"testing"
)

func TestIncrementalComponentGraphMatchesFullRebuildAcrossMixedMutations(t *testing.T) {
	rng := rand.New(rand.NewSource(0x5224))
	for trial := 0; trial < 60; trial++ {
		constraints := NewGenericConstraintSet()
		for vertex := 0; vertex < 9; vertex++ {
			name := string(rune('A' + vertex))
			if err := constraints.AddSubtypeRelation(name, name+"Seed"); err != nil { t.Fatal(err) }
		}
		for step := 0; step < 70; step++ {
			_ = constraints.RelationComponentGraph()
			if len(constraints.relations) > 0 && rng.Intn(3) == 0 {
				index := rng.Intn(len(constraints.relations))
				relation := constraints.relations[index]
				constraints.RemoveSubtypeRelation(relation.Sub, relation.Super)
			} else {
				from := string(rune('A' + rng.Intn(9)))
				to := string(rune('A' + rng.Intn(9)))
				if err := constraints.AddSubtypeRelation(from, to); err != nil {
					t.Fatalf("trial %d step %d: add %q <: %q: %v", trial, step, from, to, err)
				}
			}
			incremental := constraints.RelationComponentGraph()
			full := constraints.Clone().RelationComponentGraph()
			if !reflect.DeepEqual(incremental, full) {
				t.Fatalf("trial %d step %d: incremental graph differs from full rebuild\nincremental: %#v\nfull: %#v", trial, step, incremental, full)
			}
		}
	}
}
