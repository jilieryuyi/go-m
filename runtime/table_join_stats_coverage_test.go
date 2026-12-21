package runtime

import "testing"

func TestClassifyJoinOrderKeyStatisticsConfidence(t *testing.T) {
	key := joinOrderKeyName([]string{"tenant", "account"})
	tests := []struct {
		name string
		relation JoinOrderRelation
		want JoinStatisticsConfidence
		wantCovered uint64
		wantCoverage uint16
	}{
		{
			name: "exact frequencies",
			relation: JoinOrderRelation{Rows: 4, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 3, "B": 1}}},
			want: JoinStatisticsExact, wantCovered: 4, wantCoverage: 10000,
		},
		{
			name: "unordered histogram agrees with exact buckets",
			relation: JoinOrderRelation{Rows: 4, DistinctKeys: map[string]uint64{key: 2}, MaxKeyFrequency: map[string]uint64{key: 3}, KeyFrequencyHistogram: map[string][]uint64{key: {1, 3}}, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 3, "B": 1}}},
			want: JoinStatisticsExact, wantCovered: 4, wantCoverage: 10000,
		},
		{
			name: "empty relation exact distribution",
			relation: JoinOrderRelation{Rows: 0, KeyFrequencyByValue: map[string]map[string]uint64{key: {}}},
			want: JoinStatisticsExact, wantCovered: 0, wantCoverage: 10000,
		},
		{
			name: "exact buckets conflict with NDV",
			relation: JoinOrderRelation{Rows: 4, DistinctKeys: map[string]uint64{key: 9}, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 3, "B": 1}}},
			want: JoinStatisticsEstimated, wantCovered: 4, wantCoverage: 10000,
		},
		{
			name: "partial frequencies",
			relation: JoinOrderRelation{Rows: 4, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 2}}},
			want: JoinStatisticsEstimated, wantCovered: 2, wantCoverage: 5000,
		},
		{
			name: "invalid zero bucket",
			relation: JoinOrderRelation{Rows: 0, KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": 0}}},
			want: JoinStatisticsEstimated, wantCovered: 0, wantCoverage: 0,
		},
		{
			name: "frequency sum overflow saturates coverage",
			relation: JoinOrderRelation{Rows: ^uint64(0), KeyFrequencyByValue: map[string]map[string]uint64{key: {"A": ^uint64(0), "B": 1}}},
			want: JoinStatisticsEstimated, wantCovered: ^uint64(0), wantCoverage: 10000,
		},
		{
			name: "NDV only",
			relation: JoinOrderRelation{Rows: 10, DistinctKeys: map[string]uint64{key: 4}},
			want: JoinStatisticsEstimated, wantCoverage: 0,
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
			want: JoinStatisticsUnavailable, wantCoverage: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyJoinOrderKeyStatistics(tc.relation, []string{"tenant", "account"})
			if got.Confidence != tc.want || got.CoveredRows != tc.wantCovered || got.CoverageBasisPoints != tc.wantCoverage {
				t.Fatalf("coverage = %+v, want confidence %d, covered rows %d, and coverage %d bp", got, tc.want, tc.wantCovered, tc.wantCoverage)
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


func TestJoinStatisticsCoverageBasisPointsAvoidsOverflow(t *testing.T) {
	cases := []struct {
		covered, rows uint64
		complete bool
		want uint16
	}{
		{covered: 1, rows: 2, want: 5000},
		{covered: 1, rows: 3, want: 3333},
		{covered: 3, rows: 3, want: 10000},
		{covered: 9, rows: 3, want: 10000},
		{covered: 0, rows: 0, complete: true, want: 10000},
		{covered: 0, rows: 0, want: 0},
		{covered: ^uint64(0), rows: ^uint64(0), want: 10000},
		{covered: ^uint64(0) / 2, rows: ^uint64(0), want: 4999},
	}
	for _, tc := range cases {
		got := joinStatisticsCoverageBasisPoints(tc.covered, tc.rows, tc.complete)
		if got != tc.want {
			t.Errorf("coverage(%d/%d complete=%t)=%d, want %d",
				tc.covered, tc.rows, tc.complete, got, tc.want)
		}
	}
}
