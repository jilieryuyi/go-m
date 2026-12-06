package semantic

import (
	"fmt"
	"math/rand"
	"testing"
)

func TestGenericConstraintRelationIndexRandomizedMutationSequence(t *testing.T) {
	constraints := NewGenericConstraintSet()
	reference := make(map[genericConstraintRelationKey]bool)
	random := rand.New(rand.NewSource(159))
	for step := 0; step < 2500; step++ {
		sub := fmt.Sprintf("T%03d", random.Intn(96))
		super := fmt.Sprintf("T%03d", random.Intn(96))
		key := genericConstraintRelationKey{sub: sub, super: super}
		if random.Intn(3) == 0 {
			got := constraints.RemoveSubtypeRelation(sub, super)
			want := reference[key]
			if got != want {
				t.Fatalf("step %d: remove %s <: %s = %v, want %v", step, sub, super, got, want)
			}
			delete(reference, key)
		} else {
			if err := constraints.AddSubtypeRelation(sub, super); err != nil {
				t.Fatalf("step %d: add: %v", step, err)
			}
			if sub != super { reference[key] = true }
		}
		assertGenericRelationIndexConsistent(t, constraints)
		if len(reference) != len(constraints.relations) {
			t.Fatalf("step %d: relation count = %d, want %d", step, len(constraints.relations), len(reference))
		}
		for relation := range reference {
			if _, exists := constraints.relationIndex[relation]; !exists {
				t.Fatalf("step %d: missing relation %s <: %s", step, relation.sub, relation.super)
			}
		}
	}
}

func BenchmarkGenericConstraintRelationRemovalLookup(b *testing.B) {
	for _, count := range []int{64, 256, 1024, 4096} {
		b.Run(fmt.Sprintf("existing-relations-%d", count), func(b *testing.B) {
			b.ReportAllocs()
			for iteration := 0; iteration < b.N; iteration++ {
				constraints := NewGenericConstraintSet()
				for index := 0; index < count; index++ {
					if err := constraints.AddSubtypeRelation(fmt.Sprintf("S%06d", index), fmt.Sprintf("T%06d", index)); err != nil {
						b.Fatal(err)
					}
				}
				if !constraints.RemoveSubtypeRelation(fmt.Sprintf("S%06d", count/2), fmt.Sprintf("T%06d", count/2)) {
					b.Fatal("expected middle relation to be removed")
				}
			}
		})
	}
}
