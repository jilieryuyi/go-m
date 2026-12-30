package semantic

import (
	"fmt"
	"testing"
)

func BenchmarkGenericConstraintRelationLookupAndAppend(b *testing.B) {
	for _, count := range []int{64, 256, 1024, 4096} {
		b.Run(fmt.Sprintf("existing-relations-%d", count), func(b *testing.B) {
			constraints := NewGenericConstraintSet()
			for index := 0; index < count; index++ {
				if err := constraints.AddSubtypeRelation(fmt.Sprintf("S%06d", index), fmt.Sprintf("T%06d", index)); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				if err := constraints.AddSubtypeRelation(fmt.Sprintf("N%06d", index), fmt.Sprintf("M%06d", index)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
