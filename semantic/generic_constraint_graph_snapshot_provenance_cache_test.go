package semantic

import "testing"

func TestGraphSnapshotReflectsProvenanceAfterTopologyCacheReuse(t *testing.T) {
	constraints := NewGenericConstraintSet()
	first := SourceSpan{File: "first.m", Start: 1, End: 2}
	second := SourceSpan{File: "second.m", Start: 3, End: 4}
	if err := constraints.AddSubtypeRelationAt("A", "B", &first); err != nil { t.Fatal(err) }
	before := constraints.GraphSnapshot()
	if !constraints.componentGraphCached { t.Fatal("GraphSnapshot should warm component graph") }
	if err := constraints.AddSubtypeRelationAt("A", "B", &second); err != nil { t.Fatal(err) }
	if !constraints.componentGraphCached { t.Fatal("provenance-only update should retain component graph") }
	after := constraints.GraphSnapshot()
	if len(after.Edges) != 1 || len(after.Edges[0].Locations) != 2 {
		t.Fatalf("snapshot edge locations = %#v, want both source spans", after.Edges)
	}
	if len(before.Edges) != 1 || len(before.Edges[0].Locations) != 1 {
		t.Fatalf("previous snapshot was mutated: %#v", before.Edges)
	}
	if after.Components[0][0] != "A" || after.Components[1][0] != "B" {
		t.Fatalf("topology changed unexpectedly: %#v", after.Components)
	}
}
