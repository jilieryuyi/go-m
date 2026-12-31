package semantic

import (
	"fmt"
	"testing"
)

func BenchmarkGenericConstraintIncrementalRelationMutation(b *testing.B) {
	for _, count := range []int{64, 256, 1024} {
		b.Run(fmt.Sprintf("nodes-%d/add-safe-edge", count), func(b *testing.B) {
			base := benchmarkGenericConstraintChain(count)
			_ = base.RelationComponentGraph()
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				constraints := base.Clone()
				_ = constraints.RelationComponentGraph()
				from := fmt.Sprintf("T%06d", count/2)
				to := fmt.Sprintf("T%06d", count-1)
				if err := constraints.AddSubtypeRelation(from, to); err != nil { b.Fatal(err) }
				_ = constraints.RelationComponentGraph()
			}
		})
		b.Run(fmt.Sprintf("nodes-%d/add-cycle-fallback", count), func(b *testing.B) {
			base := benchmarkGenericConstraintChain(count)
			_ = base.RelationComponentGraph()
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				constraints := base.Clone()
				_ = constraints.RelationComponentGraph()
				if err := constraints.AddSubtypeRelation(fmt.Sprintf("T%06d", count-1), "T000000"); err != nil { b.Fatal(err) }
				_ = constraints.RelationComponentGraph()
			}
		})
	}
}


func BenchmarkGenericConstraintIncrementalBackwardNarrowInterval(b *testing.B) {
	for _, count := range []int{64, 256, 1024, 4096} {
		b.Run(fmt.Sprintf("nodes-%d", count), func(b *testing.B) {
			base := benchmarkGenericConstraintDisjointPairs(count)
			_ = base.RelationComponentGraph()
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				constraints := base.Clone()
				_ = constraints.RelationComponentGraph()
				// Each pair is an independent edge. This backward insertion
				// affects only the first two pairs, regardless of graph size.
				if err := constraints.AddSubtypeRelation("N000004", "N000000"); err != nil {
					b.Fatal(err)
				}
				_ = constraints.RelationComponentGraph()
			}
		})
	}
}

func benchmarkGenericConstraintDisjointPairs(count int) *GenericConstraintSet {
	constraints := NewGenericConstraintSet()
	// A four-node chain occupies the first four topological positions.
	for index := 0; index < 3; index++ {
		if err := constraints.AddSubtypeRelation(
			fmt.Sprintf("N%06d", index), fmt.Sprintf("N%06d", index+1),
		); err != nil {
			panic(err)
		}
	}
	// The remaining disjoint pairs are ordered after the chain. Inserting
	// N000004 -> N000000 is backward but acyclic and affects a five-node
	// interval independent of the total graph size.
	for index := 4; index+1 < count; index += 2 {
		if err := constraints.AddSubtypeRelation(
			fmt.Sprintf("N%06d", index), fmt.Sprintf("N%06d", index+1),
		); err != nil {
			panic(err)
		}
	}
	return constraints
}
