package runtime

import (
	"fmt"
	"testing"
)

func BenchmarkPlanJoinStatisticsCatalogEvictions(b *testing.B) {
	for _, tc := range []struct {
		name string
		count int
		maxEntries int
		maxBytes int64
		incoming int64
	}{
		{name: "no-eviction-256", count: 256, maxEntries: 512, maxBytes: 256 * 128 + 128, incoming: 128},
		{name: "one-eviction-256", count: 256, maxEntries: 512, maxBytes: 256 * 128, incoming: 128},
		{name: "many-evictions-256", count: 256, maxEntries: 512, maxBytes: 256 * 128, incoming: 128 * 128},
		{name: "many-evictions-4096", count: 4096, maxEntries: 8192, maxBytes: 4096 * 128, incoming: 4096 * 64},
	} {
		b.Run(tc.name, func(b *testing.B) {
			entries := make(map[string]joinStatisticsCatalogEntry, tc.count)
			for i := 0; i < tc.count; i++ {
				name := fmt.Sprintf("snapshot-%05d", i)
				entries[name] = joinStatisticsCatalogEntry{
					order: uint64(i + 1),
					snapshot: JoinStatisticsSnapshot{EstimatedBytes: 128},
				}
			}
			baseBytes := int64(tc.count * 128)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _, err := planJoinStatisticsCatalogEvictions(
					entries, "", false, baseBytes, tc.incoming, tc.maxEntries, tc.maxBytes,
				)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
