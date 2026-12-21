package runtime

import "testing"

// The DP signature is the deduplication identity for states in one relation
// subset. Every field that can alter future cardinality estimation or
// confidence/evidence semantics must therefore remain represented.
func TestJoinOrderStateSignatureIncludesPlanningRelevantState(t *testing.T) {
	base := joinOrderDPState{
		rows: 1000,
		heuristic: true,
		confidenceLineage: 0x123,
		evidenceLineage: 0x123456,
		coverageLineage: "coverage",
		feedbackApplied: true,
		distinct: map[string]uint64{"customer": 100, "region": 20},
		maxFrequency: map[string]uint64{"customer": 7, "region": 3, "skew_only": 11},
		valueFrequency: map[string]map[string]uint64{
			"customer": {"north": 60, "south": 40},
			"region": {"east": 12, "west": 8},
		},
	}
	original := joinOrderStateSignature(base)
	mutations := []struct {
		name string
		edit func(*joinOrderDPState)
	}{
		{"rows", func(s *joinOrderDPState) { s.rows++ }},
		{"heuristic", func(s *joinOrderDPState) { s.heuristic = !s.heuristic }},
		{"confidence lineage", func(s *joinOrderDPState) { s.confidenceLineage++ }},
		{"evidence lineage", func(s *joinOrderDPState) { s.evidenceLineage++ }},
		{"coverage lineage", func(s *joinOrderDPState) { s.coverageLineage += "x" }},
		{"feedback applied", func(s *joinOrderDPState) { s.feedbackApplied = !s.feedbackApplied }},
		{"distinct NDV", func(s *joinOrderDPState) { s.distinct["customer"]++ }},
		{"max frequency", func(s *joinOrderDPState) { s.maxFrequency["customer"]++ }},
		{"max-frequency-only key", func(s *joinOrderDPState) { s.maxFrequency["skew_only"]++ }},
		{"value frequency", func(s *joinOrderDPState) { s.valueFrequency["customer"]["north"]++ }},
		{"value-frequency key", func(s *joinOrderDPState) { s.valueFrequency["customer"]["north-east"] = 1 }},
		{"distribution key", func(s *joinOrderDPState) { s.valueFrequency["new-key"] = map[string]uint64{"v": 1} }},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			changed := cloneJoinOrderSignatureTestState(base)
			mutation.edit(&changed)
			if got := joinOrderStateSignature(changed); got == original {
				t.Fatalf("signature did not change after modifying %s", mutation.name)
			}
		})
	}
}

func TestJoinOrderStateSignatureIgnoresMapInsertionOrder(t *testing.T) {
	left := joinOrderDPState{
		rows: 900,
		distinct: map[string]uint64{"a": 1, "b": 2, "c": 3},
		maxFrequency: map[string]uint64{"a": 4, "extra": 5, "c": 6},
		valueFrequency: map[string]map[string]uint64{
			"a": {"x": 1, "y": 2, "z": 3},
			"b": {"m": 4, "n": 5},
		},
	}
	right := joinOrderDPState{
		rows: 900,
		distinct: make(map[string]uint64),
		maxFrequency: make(map[string]uint64),
		valueFrequency: make(map[string]map[string]uint64),
	}
	for _, key := range []string{"c", "b", "a"} {
		right.distinct[key] = left.distinct[key]
	}
	for _, key := range []string{"c", "extra", "a"} {
		right.maxFrequency[key] = left.maxFrequency[key]
	}
	for _, key := range []string{"b", "a"} {
		right.valueFrequency[key] = make(map[string]uint64)
		for _, value := range []string{"z", "y", "x", "n", "m"} {
			if frequency, ok := left.valueFrequency[key][value]; ok {
				right.valueFrequency[key][value] = frequency
			}
		}
	}
	if got, want := joinOrderStateSignature(right), joinOrderStateSignature(left); got != want {
		t.Fatalf("signature depends on map insertion order:\ngot=%q\nwant=%q", got, want)
	}
}

func cloneJoinOrderSignatureTestState(source joinOrderDPState) joinOrderDPState {
	clone := source
	clone.distinct = make(map[string]uint64, len(source.distinct))
	for key, value := range source.distinct {
		clone.distinct[key] = value
	}
	clone.maxFrequency = make(map[string]uint64, len(source.maxFrequency))
	for key, value := range source.maxFrequency {
		clone.maxFrequency[key] = value
	}
	clone.valueFrequency = make(map[string]map[string]uint64, len(source.valueFrequency))
	for key, buckets := range source.valueFrequency {
		copyBuckets := make(map[string]uint64, len(buckets))
		for value, frequency := range buckets {
			copyBuckets[value] = frequency
		}
		clone.valueFrequency[key] = copyBuckets
	}
	return clone
}
