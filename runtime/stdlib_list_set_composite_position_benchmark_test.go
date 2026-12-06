package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkListValueSetCompositeLookupPositions characterizes exact fingerprint lookup at representative hit positions and for a complete miss.
// The comparison metric excludes setup and is intentionally deterministic.
func BenchmarkListValueSetCompositeLookupPositions(b *testing.B) {
	for _, size := range []int{100, 1000, 10000} {
		set := &listValueSet{}
		values := make([]Value, size)
		for i := 0; i < size; i++ {
			payload := ListValue(
				TextValue("stable"),
				ListValue(NumberFromInt64(int64(i%13)), NumberFromInt64(int64(i%17))),
			)
			value, err := RecordValue(
				RecordField{Name: "id", Value: NumberFromInt64(int64(i))},
				RecordField{Name: "payload", Value: payload},
			)
			if err != nil {
				b.Fatal(err)
			}
			values[i] = value
			set.add(value)
		}

		positions := []struct {
			name  string
			query Value
		}{
			{name: "first", query: values[0]},
			{name: "middle", query: values[size/2]},
			{name: "last", query: values[size-1]},
			{name: "miss", query: compositeLookupBenchmarkValue(size)},
		}
		for _, position := range positions {
			b.Run(fmt.Sprintf("records-%d/%s", size, position.name), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				startComparisons := set.stats.CompositeComparisons
				startFingerprintHits := set.stats.FingerprintHits
				for i := 0; i < b.N; i++ {
					cursor := 0
					found, err := set.contains(position.query, NewEvaluationContext(), &cursor)
					if err != nil {
						b.Fatalf("lookup = %t, err=%v", found, err)
					}
					wantFound := position.name != "miss"
					if found != wantFound {
						b.Fatalf("lookup found = %t, want %t", found, wantFound)
					}
				}
				b.StopTimer()
				comparisons := set.stats.CompositeComparisons - startComparisons
				fingerprintHits := set.stats.FingerprintHits - startFingerprintHits
				b.ReportMetric(float64(comparisons)/float64(b.N), "cmp/op")
				b.ReportMetric(float64(fingerprintHits)/float64(b.N), "fp-hit/op")
			})
		}
	}
}

func compositeLookupBenchmarkValue(id int) Value {
	payload := ListValue(
		TextValue("stable"),
		ListValue(NumberFromInt64(int64(id%13)), NumberFromInt64(int64(id%17))),
	)
	value, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(int64(id))},
		RecordField{Name: "payload", Value: payload},
	)
	if err != nil {
		panic(err)
	}
	return value
}
