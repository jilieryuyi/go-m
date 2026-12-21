package runtime

import (
	"math"
	"math/big"
	"math/rand"
	"testing"
)

func referenceJoinOrderSkewRatioCompare(lf, ln, lr, rf, rn, rr uint64) int {
	left := new(big.Int).SetUint64(lf)
	left.Mul(left, new(big.Int).SetUint64(ln))
	left.Mul(left, new(big.Int).SetUint64(rr))
	right := new(big.Int).SetUint64(rf)
	right.Mul(right, new(big.Int).SetUint64(rn))
	right.Mul(right, new(big.Int).SetUint64(lr))
	return left.Cmp(right)
}

func TestCompareJoinOrderSkewRatioAgainstBigIntBoundaryOracle(t *testing.T) {
	max := uint64(math.MaxUint64)
	cases := [][6]uint64{
		{1, 1, 1, 1, 1, 1},
		{max, max, max, max, max, max},
		{max, max, 1, max, 1, max},
		{max, 1, max, 1, max, max},
		{max, max - 1, max - 2, max - 1, max, max - 2},
		{1 << 63, 1 << 63, max, 1 << 63, 1 << 63, max - 1},
		{max, 2, max - 1, max - 1, 2, max},
		{0, max, max, 0, max, max},
		{max, 0, max, max, 0, max},
		{max, max, 0, max, max, 0},
	}
	for i, item := range cases {
		got := compareJoinOrderSkewRatio(item[0], item[1], item[2], item[3], item[4], item[5])
		want := referenceJoinOrderSkewRatioCompare(item[0], item[1], item[2], item[3], item[4], item[5])
		if got != want {
			t.Fatalf("case=%d: 192-bit comparator got %d, big.Int oracle wants %d; inputs=%v", i, got, want, item)
		}
	}

	random := rand.New(rand.NewSource(1569))
	values := []uint64{0, 1, 2, 1 << 32, 1 << 63, max - 1, max}
	for i := 0; i < 512; i++ {
		next := func() uint64 {
			if i%3 == 0 {
				return values[random.Intn(len(values))]
			}
			return random.Uint64()
		}
		lf, ln, lr, rf, rn, rr := next(), next(), next(), next(), next(), next()
		got := compareJoinOrderSkewRatio(lf, ln, lr, rf, rn, rr)
		want := referenceJoinOrderSkewRatioCompare(lf, ln, lr, rf, rn, rr)
		if got != want {
			t.Fatalf("random case=%d: 192-bit comparator got %d, big.Int oracle wants %d; inputs=%d,%d,%d,%d,%d,%d",
				i, got, want, lf, ln, lr, rf, rn, rr)
		}
	}
}
