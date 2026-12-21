package runtime

import (
	"fmt"
	"sort"
	"testing"
)

func TestPlanJoinStatisticsCatalogEvictionsMinHeapMatchesFIFOReference(t *testing.T) {
	for size := 1; size <= 96; size += 7 {
		entries := make(map[string]joinStatisticsCatalogEntry, size)
		expected := make([]joinStatisticsCatalogEvictionCandidate, 0, size)
		for i := 0; i < size; i++ {
			// Repeated order values exercise the stable name tie-breaker.
			order := uint64((i*37 + size*11) % 19)
			name := fmt.Sprintf("entry-%03d", i)
			bytes := int64((i*13)%31 + 1)
			candidate := joinStatisticsCatalogEvictionCandidate{name: name, order: order, bytes: bytes}
			expected = append(expected, candidate)
			entries[name] = joinStatisticsCatalogEntry{
				order: order,
				snapshot: JoinStatisticsSnapshot{EstimatedBytes: bytes},
			}
		}
		sort.Slice(expected, func(i, j int) bool {
			return joinStatisticsCatalogCandidateLess(expected[i], expected[j])
		})

		for evictCount := 1; evictCount <= size; evictCount += 5 {
			evictions, _, err := planJoinStatisticsCatalogEvictions(
				entries, "", false, int64(size*50), 1, size-evictCount+1, int64(size*100+100),
			)
			if err != nil {
				t.Fatalf("size=%d evict=%d: %v", size, evictCount, err)
			}
			if len(evictions) != evictCount {
				t.Fatalf("size=%d evict=%d: got %d evictions", size, evictCount, len(evictions))
			}
			for i := range evictions {
				if evictions[i] != expected[i].name {
					t.Fatalf("size=%d evict=%d at %d: got %q want %q",
						size, evictCount, i, evictions[i], expected[i].name)
				}
			}
		}
	}
}
