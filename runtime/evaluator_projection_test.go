package runtime

import "testing"

func TestEvaluatorRecordProjectionPreservesLaziness(t *testing.T) {
	got, err := evaluateSource(t, "let r = [unused = missing, keep = 5, other = alsoMissing] in r[[keep]][keep]")
	if err != nil || got.String() != "5" {
		t.Fatalf("record projection forced an unselected field: %v, %v", got, err)
	}
}

func TestEvaluatorOptionalRecordProjection(t *testing.T) {
	got, err := evaluateSource(t, "([a = 1])[[a], [missing]]?[missing]")
	if err != nil || got.String() != "null" {
		t.Fatalf("optional projection missing field = %v, %v", got, err)
	}
}
