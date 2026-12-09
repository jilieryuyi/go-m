package runtime

import "testing"

func TestJoinOrderStatsNeedRowCap(t *testing.T) {
	tests := []struct {
		name  string
		state joinOrderDPState
		rows  uint64
		want  bool
	}{
		{
			name: "unbounded distinct statistics require cap",
			state: joinOrderDPState{
				rows: 100,
				distinct: map[string]uint64{"customer": 120},
			},
			rows: 100,
			want: true,
		},
		{
			name: "unbounded frequency statistics require cap",
			state: joinOrderDPState{
				rows: 100,
				maxFrequency: map[string]uint64{"customer": 120},
			},
			rows: 100,
			want: true,
		},
		{
			name: "bounded nonselective transition skips scan",
			state: joinOrderDPState{
				rows: 100,
				statisticsBoundedByRows: true,
				distinct: map[string]uint64{"customer": 80},
				maxFrequency: map[string]uint64{"customer": 20},
			},
			rows: 100,
			want: false,
		},
		{
			name: "bounded expanding transition skips scan",
			state: joinOrderDPState{
				rows: 100,
				statisticsBoundedByRows: true,
				distinct: map[string]uint64{"customer": 80},
			},
			rows: 150,
			want: false,
		},
		{
			name: "selective transition caps inherited statistics",
			state: joinOrderDPState{
				rows: 100,
				statisticsBoundedByRows: true,
				distinct: map[string]uint64{"customer": 80},
			},
			rows: 60,
			want: true,
		},
		{
			name: "empty unbounded state skips scan",
			state: joinOrderDPState{rows: 100},
			rows: 50,
			want: false,
		},
		{
			name: "empty maps skip scan even before first bound",
			state: joinOrderDPState{
				rows: 100,
				distinct: map[string]uint64{},
				maxFrequency: map[string]uint64{},
			},
			rows: 100,
			want: false,
		},
		{
			name: "zero-row selective transition still caps",
			state: joinOrderDPState{
				rows: 100,
				statisticsBoundedByRows: true,
				maxFrequency: map[string]uint64{"customer": 1},
			},
			rows: 0,
			want: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := joinOrderStatsNeedRowCap(test.state, test.rows); got != test.want {
				t.Fatalf("joinOrderStatsNeedRowCap() = %t, want %t", got, test.want)
			}
		})
	}
}
