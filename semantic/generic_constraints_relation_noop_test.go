package semantic

import "testing"

func TestReplaceSubtypeRelationOriginsCanonicalNoOpPreservesGraphVersion(t *testing.T) {
	constraints := NewGenericConstraintSet()
	locations := []SourceSpan{
		{File: "query.m", Start: 10, End: 14, StartLine: 2, StartColumn: 1, EndLine: 2, EndColumn: 5},
		{File: "query.m", Start: 30, End: 34, StartLine: 4, StartColumn: 1, EndLine: 4, EndColumn: 5},
	}
	if err := constraints.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	for index := range locations {
		if err := constraints.AddSubtypeRelationAt("T", "U", &locations[index]); err != nil {
			t.Fatal(err)
		}
	}
	constraints.GraphSnapshot()
	if !constraints.componentGraphCached {
		t.Fatal("GraphSnapshot should populate the component graph cache")
	}

	version := constraints.relationVersion
	fingerprint := constraints.Fingerprint()
	// Input order and duplicates are normalized before comparison.
	reversedWithDuplicate := []SourceSpan{locations[1], locations[0], locations[1]}
	if err := constraints.ReplaceSubtypeRelationOrigins("T", "U", reversedWithDuplicate); err != nil {
		t.Fatal(err)
	}
	if constraints.relationVersion != version {
		t.Fatalf("relation version = %d, want unchanged %d", constraints.relationVersion, version)
	}
	if !constraints.componentGraphCached {
		t.Fatal("identical canonical provenance invalidated the component graph cache")
	}
	if got := constraints.Fingerprint(); got != fingerprint {
		t.Fatalf("fingerprint changed for identical canonical provenance: %q -> %q", fingerprint, got)
	}
}
