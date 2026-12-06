package semantic

import "testing"

func TestGenericConstraintSetMergeIdenticalStatePreservesGraphCache(t *testing.T) {
	left := NewGenericConstraintSet()
	first := SourceSpan{File: "query.m", Start: 4, End: 8, StartLine: 1, StartColumn: 5, EndLine: 1, EndColumn: 9}
	second := SourceSpan{File: "query.m", Start: 20, End: 24, StartLine: 3, StartColumn: 1, EndLine: 3, EndColumn: 5}
	if err := left.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	if err := left.AddSubtypeRelationAt("T", "U", &first); err != nil {
		t.Fatal(err)
	}
	if err := left.AddSubtypeRelationAt("T", "U", &second); err != nil {
		t.Fatal(err)
	}

	right := NewGenericConstraintSet()
	if err := right.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	if err := right.AddSubtypeRelationAt("T", "U", &second); err != nil {
		t.Fatal(err)
	}
	if err := right.AddSubtypeRelationAt("T", "U", &first); err != nil {
		t.Fatal(err)
	}

	left.GraphSnapshot()
	if !left.componentGraphCached {
		t.Fatal("GraphSnapshot should populate the component graph cache")
	}
	version := left.relationVersion
	fingerprint := left.Fingerprint()
	if err := left.Merge(right); err != nil {
		t.Fatalf("Merge() error = %v", err)
	}
	if left.relationVersion != version {
		t.Fatalf("relation version = %d, want unchanged %d", left.relationVersion, version)
	}
	if !left.componentGraphCached {
		t.Fatal("idempotent Merge invalidated the component graph cache")
	}
	if got := left.Fingerprint(); got != fingerprint {
		t.Fatalf("fingerprint changed after idempotent Merge: %q -> %q", fingerprint, got)
	}
	if got := len(left.GraphSnapshot().Edges[0].Locations); got != 2 {
		t.Fatalf("merged declaration locations = %d, want 2", got)
	}
}

func TestGenericConstraintSetMergeEmptySourcePreservesGraphCache(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil {
		t.Fatal(err)
	}
	constraints.GraphSnapshot()
	if !constraints.componentGraphCached {
		t.Fatal("GraphSnapshot should populate the component graph cache")
	}
	version := constraints.relationVersion
	if err := constraints.Merge(NewGenericConstraintSet()); err != nil {
		t.Fatalf("Merge(empty) error = %v", err)
	}
	if constraints.relationVersion != version {
		t.Fatalf("relation version = %d, want %d", constraints.relationVersion, version)
	}
	if !constraints.componentGraphCached {
		t.Fatal("Merge(empty) invalidated the component graph cache")
	}
}
