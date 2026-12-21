package runtime

import (
	"fmt"
	"testing"
)

func TestJoinOrderStatsNeedRowCapForUnboundedStatistics(t *testing.T) {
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


func BenchmarkJoinOrderStatsNeedRowCap(b *testing.B) {
	for _, size := range []int{0, 1, 64, 256} {
		distinct := make(map[string]uint64, size)
		maxFrequency := make(map[string]uint64, size)
		for i := 0; i < size; i++ {
			key := fmt.Sprintf("key-%d", i)
			distinct[key] = uint64(i + 1)
			maxFrequency[key] = uint64(i + 1)
		}
		b.Run(fmt.Sprintf("entries_%d/empty_or_bounded", size), func(b *testing.B) {
			state := joinOrderDPState{
				rows: 1000, distinct: distinct, maxFrequency: maxFrequency,
				statisticsBoundedByRows: true,
			}
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = joinOrderStatsNeedRowCap(state, 1000)
			}
		})
		b.Run(fmt.Sprintf("entries_%d/selective", size), func(b *testing.B) {
			state := joinOrderDPState{
				rows: 1000, distinct: distinct, maxFrequency: maxFrequency,
				statisticsBoundedByRows: true,
			}
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = joinOrderStatsNeedRowCap(state, 500)
			}
		})
	}
}

func TestCloneJoinOrderStatsCappedMatchesCloneThenCapAndIsolatesParent(t *testing.T) {
	tests := []struct {
		name string
		source map[string]uint64
		maxRows uint64
		extraCapacity int
	}{
		{name: "mixed values", source: map[string]uint64{"below": 3, "equal": 7, "above": 19}, maxRows: 7, extraCapacity: 2},
		{name: "zero row cap", source: map[string]uint64{"a": 1, "b": 0}, maxRows: 0},
		{name: "empty source", source: map[string]uint64{}, maxRows: 5},
		{name: "nil source", source: nil, maxRows: 5},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := cloneJoinDistinctCapacity(test.source, 0)
			want := cloneJoinDistinctCapacity(test.source, test.extraCapacity)
			for key, value := range want {
				want[key] = minUint64(value, test.maxRows)
			}
			got := cloneJoinOrderStatsCapped(test.source, test.maxRows, test.extraCapacity)
			if len(got) != len(want) {
				t.Fatalf("result length = %d, want %d", len(got), len(want))
			}
			for key, wantValue := range want {
				if gotValue, exists := got[key]; !exists || gotValue != wantValue {
					t.Fatalf("result[%q] = %d (exists=%t), want %d", key, gotValue, exists, wantValue)
				}
			}
			if len(test.source) != len(before) {
				t.Fatal("source map length changed")
			}
			for key, value := range before {
				if test.source[key] != value {
					t.Fatalf("source[%q] mutated: got %d, want %d", key, test.source[key], value)
				}
			}
		})
	}
}

func BenchmarkJoinOrderStatsRowCapClone(b *testing.B) {
	for _, size := range []int{8, 64, 256, 1024} {
		source := make(map[string]uint64, size)
		for i := 0; i < size; i++ {
			source[fmt.Sprintf("key-%04d", i)] = uint64(i + 1)
		}
		b.Run(fmt.Sprintf("entries_%d/fused", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = cloneJoinOrderStatsCapped(source, uint64(size/2), 8)
			}
		})
		b.Run(fmt.Sprintf("entries_%d/clone_then_cap", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				branch := cloneJoinDistinctCapacity(source, 8)
				for key, value := range branch {
					branch[key] = minUint64(value, uint64(size/2))
				}
			}
		})
	}
}
