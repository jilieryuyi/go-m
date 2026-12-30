package runtime

import "testing"

func TestJoinOrderParetoDominanceStatisticsKeyBoundaries(t *testing.T) {
	base := joinOrderDPState{
		rows: 10, work: 10,
		distinct: map[string]uint64{"customer": 8},
		maxFrequency: map[string]uint64{"customer": 3},
		valueFrequency: map[string]map[string]uint64{"customer": {"alice": 6, "bob": 4}},
	}
	cases := []struct {
		name string
		left joinOrderDPState
		right joinOrderDPState
		want bool
	}{
		{name: "same map length different NDV key", left: func() joinOrderDPState { s := base; s.rows = 9; s.distinct = map[string]uint64{"region": 8}; return s }(), right: base, want: false},
		{name: "same map length different max-frequency key", left: func() joinOrderDPState { s := base; s.rows = 9; s.maxFrequency = map[string]uint64{"region": 3}; return s }(), right: base, want: false},
		{name: "same histogram size different outer key", left: func() joinOrderDPState { s := base; s.rows = 9; s.valueFrequency = map[string]map[string]uint64{"region": {"alice": 6, "bob": 4}}; return s }(), right: base, want: false},
		{name: "same histogram bucket count different value key", left: func() joinOrderDPState { s := base; s.rows = 9; s.valueFrequency = map[string]map[string]uint64{"customer": {"alice": 6, "carol": 4}}; return s }(), right: base, want: false},
		{name: "nil and empty top-level maps are equivalent", left: func() joinOrderDPState { s := base; s.rows = 9; s.distinct = nil; s.maxFrequency = nil; s.valueFrequency = nil; return s }(), right: joinOrderDPState{rows: 10, work: 10, distinct: map[string]uint64{}, maxFrequency: map[string]uint64{}, valueFrequency: map[string]map[string]uint64{}}, want: true},
		{name: "nil and empty nested buckets are equivalent", left: joinOrderDPState{rows: 9, work: 10, valueFrequency: map[string]map[string]uint64{"k": nil}}, right: joinOrderDPState{rows: 10, work: 10, valueFrequency: map[string]map[string]uint64{"k": {}}}, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := joinOrderDPStateDominates(tc.left, tc.right)
			if got != tc.want { t.Fatalf("production dominance=%t, want %t", got, tc.want) }
			measured := joinOrderDPStateDominatesMeasured(tc.left, tc.right, nil)
			if measured != tc.want { t.Fatalf("measured dominance=%t, want %t", measured, tc.want) }
			leftSummary := summarizeJoinOrderDPState(tc.left)
			rightSummary := summarizeJoinOrderDPState(tc.right)
			summarized := joinOrderDPStateDominatesSummarized(tc.left, tc.right, leftSummary, rightSummary)
			if summarized != tc.want { t.Fatalf("summarized dominance=%t, want %t", summarized, tc.want) }
		})
	}
}
