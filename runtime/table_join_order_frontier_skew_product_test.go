package runtime

import (
	"math/big"
	"math/bits"
	"math/rand"
	"testing"
)

func referenceJoinOrderSkewProduct(high, low, multiplier uint64) *big.Int {
	value := new(big.Int).SetUint64(high)
	value.Lsh(value, 64)
	value.Or(value, new(big.Int).SetUint64(low))
	return value.Mul(value, new(big.Int).SetUint64(multiplier))
}

func TestJoinOrderSkewProduct128MatchesBigInt(t *testing.T) {
	random := rand.New(rand.NewSource(0x5eed1628))
	values := []uint64{0, 1, 2, 1<<32 - 1, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(0)}
	for iteration := 0; iteration < 4096; iteration++ {
		high, low, multiplier := random.Uint64(), random.Uint64(), random.Uint64()
		if iteration < len(values) {
			high, low, multiplier = values[iteration], values[len(values)-1-iteration], values[(iteration*3)%len(values)]
		}
		gotHigh, gotMiddle, gotLow := multiplyJoinOrderSkewProduct128(high, low, multiplier)
		got := new(big.Int).SetUint64(gotHigh)
		got.Lsh(got, 64)
		got.Or(got, new(big.Int).SetUint64(gotMiddle))
		got.Lsh(got, 64)
		got.Or(got, new(big.Int).SetUint64(gotLow))
		want := referenceJoinOrderSkewProduct(high, low, multiplier)
		if got.Cmp(want) != 0 {
			t.Fatalf("iteration=%d: product mismatch\ngot=%s\nwant=%s", iteration, got, want)
		}
	}
}

func TestJoinOrderSkewProductComparisonMatchesBigInt(t *testing.T) {
	random := rand.New(rand.NewSource(0x1628cafe))
	values := []uint64{0, 1, 2, 1<<32 - 1, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(0)}
	for iteration := 0; iteration < 8192; iteration++ {
		leftFrequency, leftNDV, leftRows := random.Uint64(), random.Uint64(), random.Uint64()
		rightFrequency, rightNDV, rightRows := random.Uint64(), random.Uint64(), random.Uint64()
		if iteration < len(values) {
			leftFrequency, leftNDV, leftRows = values[iteration], values[(iteration+1)%len(values)], values[(iteration+2)%len(values)]
			rightFrequency, rightNDV, rightRows = values[(iteration+3)%len(values)], values[(iteration+4)%len(values)], values[(iteration+5)%len(values)]
		}
		left := new(big.Int).Mul(new(big.Int).SetUint64(leftFrequency), new(big.Int).SetUint64(leftNDV))
		left.Mul(left, new(big.Int).SetUint64(rightRows))
		right := new(big.Int).Mul(new(big.Int).SetUint64(rightFrequency), new(big.Int).SetUint64(rightNDV))
		right.Mul(right, new(big.Int).SetUint64(leftRows))
		want := left.Cmp(right)
		got := compareJoinOrderSkewRatio(leftFrequency, leftNDV, leftRows, rightFrequency, rightNDV, rightRows)
		if got != want {
			t.Fatalf("iteration=%d: comparison=%d, want=%d", iteration, got, want)
		}
	}
}

var joinOrderSkewCompareBenchmarkSink int

// BenchmarkJoinOrderSkewWinnerNumeratorReuse isolates the repeated-winner
// comparison cost. The legacy path recomputes both 128-bit numerators for
// every comparison; the cached path computes the candidate numerator once
// and reuses the winner numerator across the loop.
func BenchmarkJoinOrderSkewWinnerNumeratorReuse(b *testing.B) {
	const winnerFrequency = uint64(7919)
	const winnerNDV = uint64(104729)
	const winnerRows = uint64(999983)
	winnerHigh, winnerLow := bits.Mul64(winnerFrequency, winnerNDV)
	candidateFrequencies := make([]uint64, 1024)
	candidateNDVs := make([]uint64, 1024)
	candidateRows := make([]uint64, 1024)
	for index := range candidateFrequencies {
		candidateFrequencies[index] = uint64(1 + (index*3571)%100003)
		candidateNDVs[index] = uint64(1 + (index*7919)%65521)
		candidateRows[index] = uint64(1 + (index*104729)%999983)
	}
	b.Run("recompute_both_numerators", func(b *testing.B) {
		b.ReportAllocs()
		var result int
		b.ResetTimer()
		for iteration := 0; iteration < b.N; iteration++ {
			index := iteration & 1023
			result += compareJoinOrderSkewRatio(
				candidateFrequencies[index], candidateNDVs[index], candidateRows[index],
				winnerFrequency, winnerNDV, winnerRows,
			)
		}
		joinOrderSkewCompareBenchmarkSink = result
	})
	b.Run("reuse_winner_numerator", func(b *testing.B) {
		b.ReportAllocs()
		var result int
		b.ResetTimer()
		for iteration := 0; iteration < b.N; iteration++ {
			index := iteration & 1023
			candidateHigh, candidateLow := bits.Mul64(candidateFrequencies[index], candidateNDVs[index])
			result += compareJoinOrderSkewProducts(
				candidateHigh, candidateLow, candidateRows[index],
				winnerHigh, winnerLow, winnerRows,
			)
		}
		joinOrderSkewCompareBenchmarkSink = result
	})
}
