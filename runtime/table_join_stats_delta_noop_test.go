package runtime

import (
	"reflect"
	"testing"
)

func TestApplyTableJoinStatisticsDeltaCopyOnWriteNoOpSharesSnapshotPayload(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	empty := map[string]map[string]uint64{key: {}, composite: {}}

	updated, err := applyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{
		AddedKeyFrequencyByValue: empty,
		RemovedKeyFrequencyByValue: empty,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.ValueOf(updated.Relation.KeyFrequencyByValue).Pointer() != reflect.ValueOf(current.Relation.KeyFrequencyByValue).Pointer() {
		t.Fatal("no-op delta copied the top-level frequency map")
	}
	if reflect.ValueOf(updated.Relation.DistinctKeys).Pointer() != reflect.ValueOf(current.Relation.DistinctKeys).Pointer() {
		t.Fatal("no-op delta copied distinct-key metadata")
	}
	if &updated.Relation.KeyFrequencyHistogram[key][0] != &current.Relation.KeyFrequencyHistogram[key][0] {
		t.Fatal("no-op delta copied histogram storage")
	}
	if &updated.CompleteKeyVectors[0][0] != &current.CompleteKeyVectors[0][0] {
		t.Fatal("no-op delta copied complete key vectors")
	}
}

func TestApplyTableJoinStatisticsDeltaCopyOnWriteNoOpStillValidatesShape(t *testing.T) {
	current := deltaFixture()
	key := joinOrderKeyName([]string{"key"})
	unknown := joinOrderKeyName([]string{"unknown"})
	tests := []struct {
		name string
		added map[string]map[string]uint64
		removed map[string]map[string]uint64
	}{
		{
			name: "missing complete vector",
			added: map[string]map[string]uint64{key: {}},
			removed: map[string]map[string]uint64{key: {}},
		},
		{
			name: "unknown vector with matching cardinality",
			added: map[string]map[string]uint64{key: {}, unknown: {}},
			removed: map[string]map[string]uint64{key: {}, unknown: {}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := applyTableJoinStatisticsDelta(current, TableJoinStatisticsDelta{
				AddedKeyFrequencyByValue: tc.added,
				RemovedKeyFrequencyByValue: tc.removed,
			}, true)
			if err == nil {
				t.Fatal("no-op delta with invalid vector shape was accepted")
			}
		})
	}
}
