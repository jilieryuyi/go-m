package runtime

import "testing"

func TestJoinOrderDiscardedSignatureCacheLimitBounds(t *testing.T) {
	tests := []struct {
		capacity int
		want     int
	}{
		{capacity: 1, want: 64},
		{capacity: 8, want: 64},
		{capacity: 16, want: 64},
		{capacity: 17, want: 68},
		{capacity: 256, want: 1024},
		{capacity: 1024, want: 4096},
		{capacity: 2048, want: 4096},
		{capacity: int(^uint(0) >> 1), want: 4096},
		{capacity: 0, want: 64},
		{capacity: -1, want: 64},
		{capacity: -int(^uint(0)>>1) - 1, want: 64},
	}
	for _, test := range tests {
		if got := joinOrderDiscardedSignatureCacheLimit(test.capacity); got != test.want {
			t.Errorf("capacity=%d: cache limit=%d, want %d", test.capacity, got, test.want)
		}
	}
}
