package semantic

import (
	"fmt"
	"testing"
)

func benchmarkGenericConstraintStar(size int) *GenericConstraintSet {
	constraints := NewGenericConstraintSet()
	for index := 0; index < size; index++ {
		if err := constraints.AddSubtypeRelation("Root", fmt.Sprintf("Leaf%06d", index)); err != nil {
			panic(err)
		}
	}
	return constraints
}

func BenchmarkGenericConstraintSCCGraph(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		for _, shape := range []string{"chain", "star", "cycle"} {
			b.Run(fmt.Sprintf("%s/%d", shape, size), func(b *testing.B) {
				var constraints *GenericConstraintSet
				switch shape {
				case "chain":
					constraints = benchmarkGenericConstraintChain(size)
				case "star":
					constraints = benchmarkGenericConstraintStar(size)
				case "cycle":
					constraints = benchmarkGenericConstraintCycles(size)
				}
				b.Run("cached", func(b *testing.B) {
					b.ReportAllocs()
					_ = constraints.relationComponentGraph()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						_ = constraints.relationComponentGraph()
					}
				})
				b.Run("rebuild", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						constraints.componentGraphCached = false
						_ = constraints.relationComponentGraph()
					}
				})
			})
		}
	}
}

func TestRelationComponentsHandleHighFanoutDeterministically(t *testing.T) {
	constraints := benchmarkGenericConstraintStar(512)
	first := constraints.RelationComponents()
	second := constraints.RelationComponents()
	if len(first) != 513 {
		t.Fatalf("got %d components, want 513", len(first))
	}
	if len(second) != len(first) {
		t.Fatalf("component count changed: %d != %d", len(first), len(second))
	}
	for index := range first {
		if first[index][0] != second[index][0] {
			t.Fatalf("component order changed at %d: %v != %v", index, first[index], second[index])
		}
	}
}
