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
