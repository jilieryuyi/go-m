package runtime

import (
	"math/bits"
	"testing"
)

func FuzzJoinOrderExpandableRelationMaskMatchesScan(f *testing.F) {
	f.Add([]byte{6, 1, 2, 4, 8, 16, 32, 64, 128})
	f.Add([]byte{})
	f.Add([]byte{12, 255, 0, 255, 0, 255})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256 {
			data = data[:256]
		}
		n := 2
		if len(data) > 0 {
			n += int(data[0] % 11)
		}
		neighborMasks := make([]uint16, n)
		for left := 0; left < n; left++ {
			for right := left + 1; right < n; right++ {
				var value byte
				if len(data) > 0 {
					value = data[(left*n+right)%len(data)]
				}
				if value&1 != 0 {
					neighborMasks[left] |= uint16(1) << right
					neighborMasks[right] |= uint16(1) << left
				}
			}
		}
		var mask uint64
		if len(data) > 1 {
			for i := 0; i < n; i++ {
				if data[(i+1)%len(data)]&2 != 0 {
					mask |= uint64(1) << i
				}
			}
		}
		if mask == 0 {
			mask = 1
		}
		order := make([]int, 0, n)
		for remaining := mask; remaining != 0; remaining &= remaining - 1 {
			order = append(order, bits.TrailingZeros64(remaining))
		}

		got := joinOrderExpandableRelationMask(mask, order, neighborMasks)
		var want uint64
		for candidate := 0; candidate < n; candidate++ {
			bit := uint64(1) << candidate
			if mask&bit != 0 {
				continue
			}
			for _, prior := range order {
				if neighborMasks[prior]&(uint16(1)<<candidate) != 0 {
					want |= bit
					break
				}
			}
		}
		if got != want {
			t.Fatalf("candidate mask mismatch: n=%d mask=%b order=%v neighbors=%v got=%b want=%b",
				n, mask, order, neighborMasks, got, want)
		}
	})
}

func TestJoinOrderExpandableRelationMaskSparseAndDenseGraphs(t *testing.T) {
	tests := []struct {
		name string
		neighbors []uint16
		mask uint64
		order []int
		want uint64
	}{
		{
			name: "sparse path",
			neighbors: []uint16{1 << 1, (1 << 0) | (1 << 2), (1 << 1) | (1 << 3), 1 << 2},
			mask: 0b0011, order: []int{0, 1}, want: 0b0100,
		},
		{
			name: "dense prefix",
			neighbors: []uint16{0b1110, 0b1101, 0b1011, 0b0111},
			mask: 0b0011, order: []int{0, 1}, want: 0b1100,
		},
		{
			name: "disconnected remaining component",
			neighbors: []uint16{1 << 1, 1 << 0, 1 << 3, 1 << 2},
			mask: 0b0011, order: []int{0, 1}, want: 0,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := joinOrderExpandableRelationMask(test.mask, test.order, test.neighbors); got != test.want {
				t.Fatalf("got %04b, want %04b", got, test.want)
			}
		})
	}
}
