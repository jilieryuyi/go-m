package runtime

import (
	"fmt"
	"testing"
)

// TestJoinOrderStatisticsQualityProfilesRemainDeterministic exercises sparse,
// absent, zero, and out-of-range statistics without assuming that malformed
// estimates are equivalent to valid estimates.
func TestJoinOrderStatisticsQualityProfilesRemainDeterministic(t *testing.T) {
	const relationCount = 7
	base := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for i := range base {
		base[i] = JoinOrderRelation{
			Name: fmt.Sprintf("quality_r%d", i),
			Rows: uint64(700 + i*101),
		}
		if i > 0 {
			key := fmt.Sprintf("quality_edge_%d", i-1)
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i - 1, RightRelation: i,
				LeftKey: key, RightKey: key,
			})
		}
	}

	makeProfile := func(kind string) []JoinOrderRelation {
		out := make([]JoinOrderRelation, len(base))
		for i, relation := range base {
			out[i] = relation
			switch kind {
			case "absent":
				// Keep both statistics maps nil.
			case "empty":
				out[i].DistinctKeys = map[string]uint64{}
				out[i].MaxKeyFrequency = map[string]uint64{}
			case "zero":
				out[i].DistinctKeys = make(map[string]uint64)
				out[i].MaxKeyFrequency = make(map[string]uint64)
			case "mixed":
				out[i].DistinctKeys = make(map[string]uint64)
				out[i].MaxKeyFrequency = make(map[string]uint64)
			case "out_of_range":
				out[i].DistinctKeys = make(map[string]uint64)
				out[i].MaxKeyFrequency = make(map[string]uint64)
			}
			if i > 0 && (kind == "zero" || kind == "mixed" || kind == "out_of_range") {
				key := fmt.Sprintf("quality_edge_%d", i-1)
				switch kind {
				case "zero":
					out[i-1].DistinctKeys = ensureJoinOrderQualityProfileMap(out[i-1].DistinctKeys)
					out[i].DistinctKeys = ensureJoinOrderQualityProfileMap(out[i].DistinctKeys)
					out[i-1].DistinctKeys[key] = 0
					out[i].DistinctKeys[key] = 0
					out[i-1].MaxKeyFrequency = ensureJoinOrderQualityProfileMap(out[i-1].MaxKeyFrequency)
					out[i].MaxKeyFrequency = ensureJoinOrderQualityProfileMap(out[i].MaxKeyFrequency)
					out[i-1].MaxKeyFrequency[key] = 0
					out[i].MaxKeyFrequency[key] = 0
				case "mixed":
					out[i-1].DistinctKeys = ensureJoinOrderQualityProfileMap(out[i-1].DistinctKeys)
					out[i].DistinctKeys = ensureJoinOrderQualityProfileMap(out[i].DistinctKeys)
					out[i-1].DistinctKeys[key] = uint64(11 + i)
					out[i].DistinctKeys[key] = 0
					out[i-1].MaxKeyFrequency = ensureJoinOrderQualityProfileMap(out[i-1].MaxKeyFrequency)
					out[i].MaxKeyFrequency = ensureJoinOrderQualityProfileMap(out[i].MaxKeyFrequency)
					out[i-1].MaxKeyFrequency[key] = 3
					out[i].MaxKeyFrequency[key] = 0
				case "out_of_range":
					out[i-1].DistinctKeys = ensureJoinOrderQualityProfileMap(out[i-1].DistinctKeys)
					out[i].DistinctKeys = ensureJoinOrderQualityProfileMap(out[i].DistinctKeys)
					out[i-1].DistinctKeys[key] = out[i-1].Rows + 1
					out[i].DistinctKeys[key] = out[i].Rows + 1
					out[i-1].MaxKeyFrequency = ensureJoinOrderQualityProfileMap(out[i-1].MaxKeyFrequency)
					out[i].MaxKeyFrequency = ensureJoinOrderQualityProfileMap(out[i].MaxKeyFrequency)
					out[i-1].MaxKeyFrequency[key] = out[i-1].Rows + 1
					out[i].MaxKeyFrequency[key] = out[i].Rows + 1
				}
			}
		}
		return out
	}

	profiles := []string{"absent", "empty", "zero", "mixed", "out_of_range"}
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			relations := makeProfile(profile)
			for _, capacity := range []int{0, 1, 4, 16, 64} {
				first, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, capacity)
				if err != nil {
					t.Fatalf("capacity %d first optimization: %v", capacity, err)
				}
				second, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, capacity)
				if err != nil {
					t.Fatalf("capacity %d repeated optimization: %v", capacity, err)
				}
				if len(first.RelationOrder) != relationCount || len(second.RelationOrder) != relationCount {
					t.Fatalf("capacity %d returned incomplete plans: first=%v second=%v",
						capacity, first.RelationOrder, second.RelationOrder)
				}
				if first.EstimatedWork != second.EstimatedWork ||
					first.UsedHeuristic != second.UsedHeuristic ||
					fmt.Sprint(first.RelationOrder) != fmt.Sprint(second.RelationOrder) {
					t.Fatalf("capacity %d is non-deterministic: first=%+v second=%+v",
						capacity, first, second)
				}
			}
		})
	}
}

// ensureJoinOrderQualityProfileMap allocates a map when the profile intentionally
// starts with absent or empty statistics.
func ensureJoinOrderQualityProfileMap(input map[string]uint64) map[string]uint64 {
	if input == nil {
		return make(map[string]uint64)
	}
	return input
}
