package runtime

import (
	"fmt"
	"testing"
)

func BenchmarkPlanJoinStatisticsCatalogEvictionsHeapVsSort(b *testing.B) {
	for _, size := range []int{256, 4096, 16384} {
		for _, fraction := range []int{1, 10, 50, 90} {
			b.Run(fmt.Sprintf("heap/n=%d/k=%d", size, size*fraction/100+1), func(b *testing.B) {
				entries := make(map[string]joinStatisticsCatalogEntry, size)
				for i := 0; i < size; i++ {
					entries[fmt.Sprintf("s-%06d", i)] = joinStatisticsCatalogEntry{
						order: uint64(i + 1),
						snapshot: JoinStatisticsSnapshot{EstimatedBytes: 64},
					}
				}
				k := size*fraction/100 + 1
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					_, _, err := planJoinStatisticsCatalogEvictions(
						entries, "", false, int64(size*64), 1,
						size-k+1, int64(size*64+1),
					)
					if err != nil { b.Fatal(err) }
				}
			})
		}
	}
}
