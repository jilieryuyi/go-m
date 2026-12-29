package runtime

import (
	"strconv"
	"testing"
)

func TestJoinOrderValueFrequencyForJoinedKeysSharesImmutableDistribution(t *testing.T) {
	distribution := map[string]uint64{"north": 12, "south": 7}
	joined := joinOrderValueFrequencyForJoinedKeys("r0:region", "r1:region", distribution, 2)
	if len(joined) != 2 {
		t.Fatalf("joined key index has %d entries, want 2", len(joined))
	}
	if joined["r0:region"] == nil || joined["r1:region"] == nil {
		t.Fatal("joined key index is missing one of the base identities")
	}
	// The helper must retain the exact bucket map, not clone every bucket.
	joined["r0:region"]["north"] = 13
	if got := joined["r1:region"]["north"]; got != 13 {
		t.Fatalf("equivalent key identity sees %d, want shared value 13", got)
	}
	if got := distribution["north"]; got != 13 {
		t.Fatalf("source distribution sees %d, want shared value 13", got)
	}
	// Additional equality identities are added by the caller into the
	// pre-sized outer index; each must point at the same immutable buckets.
	joined["r2:a"] = distribution
	joined["r3:b"] = distribution
	if len(joined) != 4 {
		t.Fatalf("joined key index has %d entries after aliases, want 4", len(joined))
	}
	for key, buckets := range joined {
		if buckets["south"] != 7 {
			t.Fatalf("%s does not reference the expected distribution: %v", key, buckets)
		}
	}
}

func TestJoinOrderValueFrequencyForJoinedKeysEmptyDistribution(t *testing.T) {
	if got := joinOrderValueFrequencyForJoinedKeys("left", "right", nil, 3); got != nil {
		t.Fatalf("empty distribution returned non-nil index: %v", got)
	}
	if got := joinOrderValueFrequencyForJoinedKeys("left", "right", map[string]uint64{}, 3); got != nil {
		t.Fatalf("empty map returned non-nil index: %v", got)
	}
}

func BenchmarkJoinOrderValueFrequencyJoinedKeysSharing(b *testing.B) {
	for _, bucketCount := range []int{8, 128, 1024, 4096} {
		b.Run(strconv.Itoa(bucketCount)+"_buckets", func(b *testing.B) {
			distribution := make(map[string]uint64, bucketCount)
			for i := 0; i < bucketCount; i++ {
				distribution[string(rune(i+1))] = uint64(i + 1)
			}
			b.Run("shared_buckets", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					joined := joinOrderValueFrequencyForJoinedKeys("left", "right", distribution, 3)
					joined["third-left"] = distribution
					joined["third-right"] = distribution
					joined["fourth-left"] = distribution
					joined["fourth-right"] = distribution
					if len(joined) != 6 { b.Fatal("unexpected alias count") }
				}
			})
			b.Run("clone_each_alias_reference", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					joined := make(map[string]map[string]uint64, 6)
					for _, key := range []string{"left", "right", "third-left", "third-right", "fourth-left", "fourth-right"} {
						copyOfBuckets := make(map[string]uint64, len(distribution))
						for value, count := range distribution { copyOfBuckets[value] = count }
						joined[key] = copyOfBuckets
					}
					if len(joined) != 6 { b.Fatal("unexpected alias count") }
				}
			})
		})
	}
}
