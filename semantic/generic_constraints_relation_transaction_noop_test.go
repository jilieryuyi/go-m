package semantic

import "testing"

func TestUpdateSubtypeRelationsEquivalentReplacementPreservesGraphCache(t *testing.T) {
	constraints := NewGenericConstraintSet()
	first := SourceSpan{File: "model.m", Start: 2, End: 6, StartLine: 1, StartColumn: 3, EndLine: 1, EndColumn: 7}
	second := SourceSpan{File: "model.m", Start: 18, End: 22, StartLine: 3, StartColumn: 1, EndLine: 3, EndColumn: 5}
	if err := constraints.AddSubtypeRelation("T", "U"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("T", "U", &second); err != nil { t.Fatal(err) }
	constraints.GraphSnapshot()
	if !constraints.componentGraphCached { t.Fatal("GraphSnapshot should populate the component graph cache") }
	version, fingerprint := constraints.relationVersion, constraints.Fingerprint()
	if err := constraints.UpdateSubtypeRelations(
		[]GenericSubtypeRelationKey{{Sub: "T", Super: "U"}},
		[]GenericTypeRelation{{Sub: "T", Super: "U", Locations: []SourceSpan{second, first, second}}},
	); err != nil { t.Fatalf("UpdateSubtypeRelations() error = %v", err) }
	if constraints.relationVersion != version { t.Fatalf("relation version = %d, want unchanged %d", constraints.relationVersion, version) }
	if !constraints.componentGraphCached { t.Fatal("equivalent relation transaction invalidated the component graph cache") }
	if got := constraints.Fingerprint(); got != fingerprint { t.Fatalf("fingerprint changed: %q -> %q", fingerprint, got) }
}

func TestUpdateSubtypeRelationsMissingRemovalPreservesGraphCache(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	constraints.GraphSnapshot()
	if !constraints.componentGraphCached { t.Fatal("GraphSnapshot should populate the component graph cache") }
	version, fingerprint := constraints.relationVersion, constraints.Fingerprint()
	if err := constraints.UpdateSubtypeRelations([]GenericSubtypeRelationKey{{Sub: "missing", Super: "edge"}}, nil); err != nil {
		t.Fatalf("UpdateSubtypeRelations() error = %v", err)
	}
	if constraints.relationVersion != version { t.Fatalf("relation version = %d, want unchanged %d", constraints.relationVersion, version) }
	if !constraints.componentGraphCached { t.Fatal("removing a missing edge invalidated the component graph cache") }
	if got := constraints.Fingerprint(); got != fingerprint { t.Fatalf("fingerprint changed: %q -> %q", fingerprint, got) }
}

func TestUpdateSubtypeRelationsChangedTransactionInvalidatesGraphCache(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	constraints.GraphSnapshot()
	version := constraints.relationVersion
	if err := constraints.UpdateSubtypeRelations(
		[]GenericSubtypeRelationKey{{Sub: "A", Super: "B"}},
		[]GenericTypeRelation{{Sub: "A", Super: "C"}},
	); err != nil { t.Fatalf("UpdateSubtypeRelations() error = %v", err) }
	if constraints.relationVersion == version { t.Fatal("relation version did not change for a real graph update") }
	if constraints.componentGraphCached { t.Fatal("real graph update retained a stale component graph cache") }
	if got := constraints.GraphSnapshot().Edges; len(got) != 1 || got[0].Sub != "A" || got[0].Super != "C" {
		t.Fatalf("updated graph edges = %#v, want A <: C", got)
	}
}
