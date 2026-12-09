package runtime

import (
	"reflect"
	"testing"
)

func TestJoinOrderParetoFingerprintGroupsDoNotAssumeEqualStatisticsValues(t *testing.T) {
	states := map[string]joinOrderDPState{
		"a": {
			rows: 10, work: 10,
			distinct: map[string]uint64{"x": 10, "y": 1},
			maxFrequency: map[string]uint64{"x": 1, "y": 10},
			valueFrequency: map[string]map[string]uint64{
				"h1": {"a": 7, "b": 3},
				"h2": {"c": 4, "d": 6},
			},
		},
		"b": {
			rows: 10, work: 10,
			distinct: map[string]uint64{"x": 1, "y": 10},
			maxFrequency: map[string]uint64{"x": 10, "y": 1},
			valueFrequency: map[string]map[string]uint64{
				"h1": {"a": 3, "b": 7},
				"h2": {"c": 6, "d": 4},
			},
		},
		"c": {
			rows: 10, work: 10,
			distinct: map[string]uint64{"x": 8, "y": 2},
			maxFrequency: map[string]uint64{"x": 2, "y": 8},
			valueFrequency: map[string]map[string]uint64{
				"h1": {"a": 6, "b": 4},
				"h2": {"c": 5, "d": 5},
			},
		},
	}

	groups := buildJoinOrderParetoCompatibilityGroups(states)
	if len(groups.byKey) != 1 {
		t.Fatalf("same-key-set candidates formed %d groups, want 1", len(groups.byKey))
	}
	for leftKey, left := range states {
		for rightKey, right := range states {
			if leftKey == rightKey {
				continue
			}
			if joinOrderDPStateDominates(left, right) {
				t.Fatalf("fixture invalid: %q dominates %q despite conflicting statistics", leftKey, rightKey)
			}
		}
	}

	reference := cloneJoinOrderParetoTestStates(states)
	pruneJoinOrderDominatedStatesPairwise(reference, nil)
	want := joinOrderParetoTestSignatures(reference)
	if len(want) != len(states) {
		t.Fatalf("pairwise fixture retained %d candidates, want all %d", len(want), len(states))
	}

	for _, strategy := range []struct {
		name string
		prune func(map[string]joinOrderDPState)
	}{
		{name: "incremental", prune: func(s map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncremental(s, nil)
		}},
		{name: "partitioned_incremental", prune: func(s map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncrementalPartitioned(s, nil)
		}},
		{name: "adaptive", prune: func(s map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesAdaptive(s, nil)
		}},
	} {
		t.Run(strategy.name, func(t *testing.T) {
			gotStates := cloneJoinOrderParetoTestStates(states)
			strategy.prune(gotStates)
			got := joinOrderParetoTestSignatures(gotStates)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("frontier mismatch: got=%v want=%v", got, want)
			}
		})
	}
}
