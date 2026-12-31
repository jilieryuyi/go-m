package semantic

import "testing"

func TestRelationComponentGraphCacheReusesSnapshotAndDetachesPublicResults(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	first := constraints.relationComponentGraph()
	if !constraints.componentGraphCached { t.Fatal("graph was not cached") }
	if constraints.componentGraphVersion != constraints.relationVersion {
		t.Fatalf("cached version = %d, relation version = %d", constraints.componentGraphVersion, constraints.relationVersion)
	}
	second := constraints.relationComponentGraph()
	if len(second.Components) != len(first.Components) || len(second.Edges) != len(first.Edges) {
		t.Fatalf("cached graph changed: first=%#v second=%#v", first, second)
	}

	public := constraints.RelationComponentGraph()
	public.Components[0][0] = "public-corruption"
	public.Edges = append(public.Edges, [2]int{99, 100})
	again := constraints.RelationComponentGraph()
	if again.Components[0][0] == "public-corruption" || len(again.Edges) != 1 {
		t.Fatalf("public graph mutation leaked into cache: %#v", again)
	}
}

func TestRelationComponentGraphCacheInvalidatesOnlyOnRelationMutation(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	before := constraints.relationComponentGraph()
	version := constraints.relationVersion
	if err := constraints.AddLowerBound("A", primitive("number")); err != nil { t.Fatal(err) }
	if constraints.relationVersion != version || !constraints.componentGraphCached {
		t.Fatal("adding bound unexpectedly invalidated relation graph cache")
	}
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("A", "A"); err != nil { t.Fatal(err) }
	if constraints.relationVersion != version || !constraints.componentGraphCached {
		t.Fatal("duplicate or self relation unexpectedly invalidated relation graph cache")
	}
	if err := constraints.AddSubtypeRelation("B", "C"); err != nil { t.Fatal(err) }
	if constraints.relationVersion != version+1 || constraints.componentGraphCached {
		t.Fatal("new relation did not invalidate graph cache")
	}
	after := constraints.relationComponentGraph()
	if len(after.Components) != len(before.Components)+1 {
		t.Fatalf("updated graph has %d components, want %d", len(after.Components), len(before.Components)+1)
	}
	if len(after.Edges) != 2 { t.Fatalf("updated graph has %d edges, want 2", len(after.Edges)) }
}

func TestRelationComponentGraphCacheIsIndependentAcrossCloneAndMerge(t *testing.T) {
	original := NewGenericConstraintSet()
	if err := original.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	_ = original.relationComponentGraph()
	clone := original.Clone()
	if clone.componentGraphCached { t.Fatal("clone should lazily build its own graph snapshot") }
	if err := clone.AddSubtypeRelation("B", "C"); err != nil { t.Fatal(err) }
	if got := len(original.RelationComponentGraph().Components); got != 2 {
		t.Fatalf("original graph changed after clone mutation: %d components", got)
	}
	if got := len(clone.RelationComponentGraph().Components); got != 3 {
		t.Fatalf("clone graph after mutation has %d components, want 3", got)
	}

	other := NewGenericConstraintSet()
	if err := other.AddSubtypeRelation("C", "D"); err != nil { t.Fatal(err) }
	if err := original.Merge(other); err != nil { t.Fatal(err) }
	if got := len(original.RelationComponentGraph().Components); got != 4 {
		t.Fatalf("merged graph has %d components, want 4", got)
	}
}
