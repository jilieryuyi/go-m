package runtime

import "testing"

func TestNewJoinOrderDPLineageSnapshotsRetainedPredicates(t *testing.T) {
	parent := &joinOrderDPLineage{relationIndex: 1}
	predicates := []int{2, 5, 8}
	lineage := newJoinOrderDPLineage("signature", 9, predicates, 120, 340, parent)

	if lineage.signature != "signature" || lineage.relationIndex != 9 ||
		lineage.rows != 120 || lineage.work != 340 || lineage.parent != parent {
		t.Fatalf("lineage scalar fields or parent not preserved: %+v", lineage)
	}
	if len(lineage.predicateIndexes) != len(predicates) {
		t.Fatalf("predicate indexes=%v, want %v", lineage.predicateIndexes, predicates)
	}
	predicates[0] = 99
	if lineage.predicateIndexes[0] != 2 {
		t.Fatalf("lineage aliases reusable predicate scratch: got %v", lineage.predicateIndexes)
	}
}

func TestNewJoinOrderDPLineageAllowsEmptyPredicateSet(t *testing.T) {
	lineage := newJoinOrderDPLineage("empty", 3, nil, 7, 11, nil)
	if lineage == nil || lineage.signature != "empty" || len(lineage.predicateIndexes) != 0 {
		t.Fatalf("unexpected empty-predicate lineage: %+v", lineage)
	}
}
