package runtime

import (
	"strconv"
	"testing"
)

func TestJoinOrderIdentityCacheCapacityCoversMetadataKeys(t *testing.T) {
	relations := []JoinOrderRelation{
		{
			Name: "orders",
			DistinctKeys: map[string]uint64{"customer": 10, "region": 4},
			MaxKeyFrequency: map[string]uint64{"customer": 3},
			KeyFrequencyHistogram: map[string][]uint64{"region": {3, 1}},
			KeyFrequencyByValue: map[string]map[string]uint64{"customer": {"a": 6, "b": 4}},
		},
		{
			Name: "customers",
			DistinctKeys: map[string]uint64{"id": 10, "region": 4},
			KeyFrequencyByValue: map[string]map[string]uint64{"id": {"a": 6, "b": 4}},
		},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "customer", RightKey: "id"},
		{LeftRelation: 0, RightRelation: 1, LeftKeys: []string{"region", "customer"}, RightKeys: []string{"region_id", "customer_id"}},
	}
	got := joinOrderIdentityCacheCapacity(relations, predicates)
	if got < 12 {
		t.Fatalf("identity cache capacity = %d, want upper bound >= 12", got)
	}
	// The capacity estimate is intentionally an upper bound and may count
	// overlapping metadata/predicate identities more than once.
}

func TestJoinOrderIdentityCacheCapacityEmptyInput(t *testing.T) {
	if got := joinOrderIdentityCacheCapacity(nil, nil); got != 0 {
		t.Fatalf("empty input capacity = %d, want 0", got)
	}
}

func BenchmarkJoinOrderIdentityCacheCapacity(b *testing.B) {
	for _, width := range []int{8, 64, 256, 1024} {
		b.Run(string(rune('a'+width/8%26)), func(b *testing.B) {
			relation := JoinOrderRelation{
				DistinctKeys: make(map[string]uint64, width),
				MaxKeyFrequency: make(map[string]uint64, width/2),
				KeyFrequencyHistogram: make(map[string][]uint64, width/4),
				KeyFrequencyByValue: make(map[string]map[string]uint64, width/4),
			}
			for i := 0; i < width; i++ {
				key := "key-" + strconv.Itoa(i)
				relation.DistinctKeys[key] = uint64(i + 1)
				if i%2 == 0 { relation.MaxKeyFrequency[key] = uint64(i + 1) }
				if i%4 == 0 {
					relation.KeyFrequencyHistogram[key] = []uint64{uint64(i + 1)}
					relation.KeyFrequencyByValue[key] = map[string]uint64{"v": uint64(i + 1)}
				}
			}
			relations := []JoinOrderRelation{relation}
			predicates := make([]JoinOrderPredicate, width/4)
			for i := range predicates {
				predicates[i] = JoinOrderPredicate{LeftRelation: 0, RightRelation: 0, LeftKeys: []string{"key-" + strconv.Itoa(i*4)}, RightKeys: []string{"key-" + strconv.Itoa(i*4+1)}}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = joinOrderIdentityCacheCapacity(relations, predicates)
			}
		})
	}
}
