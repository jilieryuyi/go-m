package runtime

import (
	"fmt"
	"sort"
	"testing"
)

// BenchmarkJoinStatisticsCatalogEvictionHeapVsSortOracle compares the
// production heap planner with a deliberately simple full-sort reference.
// Entry construction is outside the timed region; each iteration measures
// candidate discovery plus the eviction-order selection itself.
func BenchmarkJoinStatisticsCatalogEvictionHeapVsSortOracle(b *testing.B) {
	for _, size := range []int{256, 4096, 16384} {
		entries := make(map[string]joinStatisticsCatalogEntry, size)
		for i := 0; i < size; i++ {
			name := fmt.Sprintf("snapshot-%06d", i)
			entries[name] = joinStatisticsCatalogEntry{
				order: uint64(i + 1),
				snapshot: JoinStatisticsSnapshot{
					Name: name,
					EstimatedBytes: 64,
				},
			}
		}

		for _, percent := range []int{1, 10, 50, 90} {
			evictions := size * percent / 100
			if evictions == 0 {
				evictions = 1
			}
			maxEntries := size - evictions + 1
			label := fmt.Sprintf("n=%d/evict=%d", size, evictions)

			b.Run("heap/"+label, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					names, _, err := planJoinStatisticsCatalogEvictions(
						entries, "", false, int64(size*64), 1,
						maxEntries, int64(size*64+1),
					)
					if err != nil {
						b.Fatal(err)
					}
					if len(names) != evictions {
						b.Fatalf("heap planner evicted %d entries, want %d", len(names), evictions)
					}
				}
			})

			b.Run("sort-oracle/"+label, func(b *testing.B) {
				type candidate struct {
					name string
					order uint64
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					candidates := make([]candidate, 0, len(entries))
					for name, entry := range entries {
						candidates = append(candidates, candidate{name: name, order: entry.order})
					}
					sort.Slice(candidates, func(i, j int) bool {
						if candidates[i].order != candidates[j].order {
							return candidates[i].order < candidates[j].order
						}
						return candidates[i].name < candidates[j].name
					})
					if len(candidates) < evictions {
						b.Fatal("oracle candidate set unexpectedly too small")
					}
					if candidates[evictions-1].order != uint64(evictions) {
						b.Fatalf("oracle boundary order = %d, want %d", candidates[evictions-1].order, evictions)
					}
				}
			})
		}
	}
}
