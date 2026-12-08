package runtime

import "testing"

func TestClassifyJoinOrderKeyStatisticsConfidence(t *testing.T) {
	key := joinOrderKeyName([]string{"tenant", "account"})
	tests := []struct {
		name string
		relation JoinOrderRelation
		want JoinStatisticsConfidence
		wantCovered uint64
	}{
		{
			name: "exact frequencies",
			relation: JoinOrderRelation{Rows: 4, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 3, "B": 1}}},
			want: JoinStatisticsExact, wantCovered: 4,
		},
		{
			name: "unordered histogram agrees with exact buckets",
			relation: JoinOrderRelation{Rows: 4, DistinctKeys: map[string]uint64{key: 2}, MaxKeyFrequency: map[string]uint64{key: 3}, KeyFrequencyHistogram: map[string][]uint64{key: {1, 3}}, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 3, "B": 1}}},
			want: JoinStatisticsExact, wantCovered: 4,
		},
		{
			name: "empty relation exact distribution",
			relation: JoinOrderRelation{Rows: 0, KeyFrequencyByValue: map[string]map[string]uint64{key: {}}},
			want: JoinStatisticsExact, wantCovered: 0,
		},
		{
			name: "exact buckets conflict with NDV",
			relation: JoinOrderRelation{Rows: 4, DistinctKeys: map[string]uint64{key: 9}, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 3, "B": 1}}},
			want: JoinStatisticsEstimated, wantCovered: 4,
		},
		{
			name: "partial frequencies",
			relation: JoinOrderRelation{Rows: 4, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 2}}},
			want: JoinStatisticsEstimated, wantCovered: 2,
		},
		{
			name: "invalid zero bucket",
			relation: JoinOrderRelation{Rows: 0, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 0}}},
			want: JoinStatisticsEstimated, wantCovered: 0,
		},
		{
			name: "NDV only",
			relation: JoinOrderRelation{Rows: 10, DistinctKeys: map[string]uint64{key: 4}},
			want: JoinStatisticsEstimated,
		},
		{
			name: "max frequency only",
			relation: JoinOrderRelation{Rows: 10, MaxKeyFrequency: map[string]uint64{key: 3}},
			want: JoinStatisticsEstimated,
		},
		{
			name: "histogram only",
			relation: JoinOrderRelation{Rows: 10, KeyFrequencyHistogram: map[string][]uint64{key: {3, 2}}},
			want: JoinStatisticsEstimated,
		},
		{
			name: "not collected",
			relation: JoinOrderRelation{Rows: 10},
			want: JoinStatisticsUnavailable,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyJoinOrderKeyStatistics(tc.relation, []string{"tenant", "account"})
			if got.Confidence != tc.want || got.CoveredRows != tc.wantCovered {
				t.Fatalf("coverage = %+v, want confidence %d and covered rows %d", got, tc.want, tc.wantCovered)
			}
			if got.Reason == "" {
				t.Fatal("classification must explain its confidence")
			}
		})
	}
}

func TestClassifyJoinOrderKeyStatisticsRejectsInvalidKeyVectors(t *testing.T) {
	for _, keys := range [][]string{nil, {}, {""}} {
		got := ClassifyJoinOrderKeyStatistics(JoinOrderRelation{Rows: 3}, keys)
		if got.Confidence != JoinStatisticsUnavailable || got.Reason == "" {
			t.Fatalf("invalid key vector %q classification = %+v", keys, got)
		}
	}
}
