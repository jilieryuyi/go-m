package runtime

import (
	"math"
	"testing"
)

func BenchmarkEvaluationContextConsumeResources(b *testing.B) {
	b.Run("combined", func(b *testing.B) {
		evaluation := NewEvaluationContextWithLimits(nil, int64(^uint64(0) >> 1), math.MaxInt64)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := evaluation.consumeResources(1, 16); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("parallel_combined", func(b *testing.B) {
		evaluation := NewEvaluationContextWithLimits(nil, math.MaxInt64, math.MaxInt64)
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if err := evaluation.consumeResources(1, 16); err != nil {
					b.Fatal(err)
				}
			}
		})
	})

	b.Run("separate_counters", func(b *testing.B) {
		evaluation := NewEvaluationContextWithLimits(nil, math.MaxInt64, math.MaxInt64)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := evaluation.consumeRows(1); err != nil {
				b.Fatal(err)
			}
			if err := evaluation.consumeBytes(16); err != nil {
				b.Fatal(err)
			}
		}
	})
}
