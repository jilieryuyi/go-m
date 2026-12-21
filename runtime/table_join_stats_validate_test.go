package runtime

import (
	"strings"
	"testing"
)

func TestValidateTableJoinStatisticsRejectsReservedCompositeKeySeparator(t *testing.T) {
	// joinOrderKeyName uses U+001F between column names. A literal occurrence
	// inside a column name would collide with a multi-column key vector.
	column := "tenant" + "\x1f" + "account"
	key := joinOrderKeyName([]string{column})
	statistics := TableJoinStatistics{
		Relation: JoinOrderRelation{
			Name: "separator_collision",
			Rows: 1,
			DistinctKeys: map[string]uint64{key: 1},
			MaxKeyFrequency: map[string]uint64{key: 1},
			KeyFrequencyHistogram: map[string][]uint64{key: {1}},
			KeyFrequencyByValue: map[string]map[string]uint64{key: {"value": 1}},
		},
		CompleteKeyVectors: [][]string{{column}},
	}
	err := ValidateTableJoinStatistics(statistics)
	if err == nil {
		t.Fatal("validator accepted a column containing the reserved composite-key separator")
	}
	if !strings.Contains(err.Error(), "reserved composite-key separator") {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

func TestValidateTableJoinStatisticsAcceptsUnambiguousCompositeVector(t *testing.T) {
	keys := []string{"tenant", "account"}
	key := joinOrderKeyName(keys)
	statistics := TableJoinStatistics{
		Relation: JoinOrderRelation{
			Name: "composite",
			Rows: 2,
			DistinctKeys: map[string]uint64{key: 2},
			MaxKeyFrequency: map[string]uint64{key: 1},
			KeyFrequencyHistogram: map[string][]uint64{key: {1, 1}},
			KeyFrequencyByValue: map[string]map[string]uint64{key: {"a": 1, "b": 1}},
		},
		CompleteKeyVectors: [][]string{keys},
	}
	if err := ValidateTableJoinStatistics(statistics); err != nil {
		t.Fatalf("valid composite vector rejected: %v", err)
	}
}
