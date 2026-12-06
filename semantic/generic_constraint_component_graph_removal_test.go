package semantic

import (
	"reflect"
	"testing"
)

func TestRemoveCrossComponentRelationIncrementallyUpdatesCondensationGraph(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"B", "C"}, {"C", "D"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	_ = constraints.RelationComponentGraph()
	version := constraints.relationVersion
	if !constraints.RemoveSubtypeRelation("B", "C") { t.Fatal("expected relation removal") }
	if !constraints.componentGraphCached { t.Fatal("cross-SCC removal should retain updated cache") }
	if constraints.componentGraphVersion != version+1 { t.Fatalf("cache version = %d, want %d", constraints.componentGraphVersion, version+1) }
	got := constraints.RelationComponentGraph()
	want := GenericConstraintComponentGraph{
		Components: [][]string{{"A"}, {"B"}, {"C"}, {"D"}},
		Edges: [][2]int{{0, 1}, {2, 3}},
		TopologicalOrder: []int{0, 1, 2, 3},
	}
	if !reflect.DeepEqual(got, want) { t.Fatalf("incremental graph = %#v, want %#v", got, want) }
}

func TestRemoveOneOfParallelRelationsKeepsCondensationEdge(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"B", "A"}, {"C", "D"}, {"D", "C"}, {"A", "C"}, {"B", "D"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	_ = constraints.RelationComponentGraph()
	if !constraints.RemoveSubtypeRelation("A", "C") { t.Fatal("expected relation removal") }
	if !constraints.componentGraphCached { t.Fatal("remaining variable relation should preserve condensation edge") }
	graph := constraints.RelationComponentGraph()
	if !reflect.DeepEqual(graph.Edges, [][2]int{{0, 1}}) { t.Fatalf("edges = %#v, want one condensation edge", graph.Edges) }
}

func TestRemoveIntraComponentRelationFallsBackToSCCRebuild(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"B", "C"}, {"C", "A"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	_ = constraints.RelationComponentGraph()
	if !constraints.RemoveSubtypeRelation("C", "A") { t.Fatal("expected relation removal") }
	if constraints.componentGraphCached { t.Fatal("internal SCC edge removal may split component and must invalidate cache") }
	graph := constraints.RelationComponentGraph()
	if !reflect.DeepEqual(graph.Components, [][]string{{"A"}, {"B"}, {"C"}}) { t.Fatalf("rebuilt components = %#v", graph.Components) }
	if !reflect.DeepEqual(graph.Edges, [][2]int{{0, 1}, {1, 2}}) { t.Fatalf("rebuilt edges = %#v", graph.Edges) }
}

func TestProvenanceOnlyMutationsPreserveComponentGraphCache(t *testing.T) {
	constraints := NewGenericConstraintSet()
	first := SourceSpan{File:"a.m", Start:1, End:2}
	second := SourceSpan{File:"b.m", Start:3, End:4}
	if err := constraints.AddSubtypeRelationAt("A", "B", &first); err != nil { t.Fatal(err) }
	_ = constraints.RelationComponentGraph()
	if err := constraints.AddSubtypeRelationAt("A", "B", &second); err != nil { t.Fatal(err) }
	if !constraints.componentGraphCached { t.Fatal("adding provenance must preserve topology cache") }
	origin := genericRelationOriginID(genericConstraintRelationID("A", "B"), first)
	if !constraints.RemoveSubtypeRelationOrigin(origin) { t.Fatal("expected origin removal") }
	if !constraints.componentGraphCached { t.Fatal("removing provenance must preserve topology cache") }
	if err := constraints.ReplaceSubtypeRelationOrigins("A", "B", []SourceSpan{second}); err != nil { t.Fatal(err) }
	if !constraints.componentGraphCached { t.Fatal("replacing provenance must preserve topology cache") }
	if got := constraints.RelationComponentGraph(); !reflect.DeepEqual(got.Components, [][]string{{"A"}, {"B"}}) { t.Fatalf("components = %#v", got.Components) }
}
