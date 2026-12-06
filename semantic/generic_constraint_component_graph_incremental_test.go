package semantic

import (
	"reflect"
	"testing"
)

func TestAddedAcyclicRelationIncrementallyUpdatesCondensationGraph(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"C", "D"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	before := constraints.RelationComponentGraph()
	if !constraints.componentGraphCached { t.Fatal("expected warmed component graph") }
	version := constraints.relationVersion
	if err := constraints.AddSubtypeRelation("B", "C"); err != nil { t.Fatal(err) }
	if !constraints.componentGraphCached {
		t.Fatal("acyclic edge between known components should update the warm condensation graph")
	}
	if constraints.componentGraphVersion != version+1 {
		t.Fatalf("cache version = %d, want %d", constraints.componentGraphVersion, version+1)
	}
	got := constraints.RelationComponentGraph()
	want := GenericConstraintComponentGraph{
		Components: before.Components,
		Edges: [][2]int{{0, 1}, {1, 2}},
		TopologicalOrder: []int{0, 1, 2, 3},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("incremental graph = %#v, want %#v", got, want)
	}
}

func TestAddedCycleFormingRelationFallsBackToFullSCCRebuild(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"B", "C"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	_ = constraints.RelationComponentGraph()
	if err := constraints.AddSubtypeRelation("C", "A"); err != nil { t.Fatal(err) }
	if constraints.componentGraphCached {
		t.Fatal("cycle-forming edge must invalidate the old condensation graph")
	}
	got := constraints.RelationComponentGraph()
	if !reflect.DeepEqual(got.Components, [][]string{{"A", "B", "C"}}) {
		t.Fatalf("rebuilt SCCs = %#v, want one three-node component", got.Components)
	}
	if len(got.Edges) != 0 || !reflect.DeepEqual(got.TopologicalOrder, []int{0}) {
		t.Fatalf("rebuilt condensation graph = %#v", got)
	}
}

func TestAddedParallelComponentRelationKeepsCondensationGraph(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"B", "A"}, {"C", "D"}, {"D", "C"}, {"A", "C"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	_ = constraints.RelationComponentGraph()
	if err := constraints.AddSubtypeRelation("B", "D"); err != nil { t.Fatal(err) }
	if !constraints.componentGraphCached {
		t.Fatal("parallel variable relation should not invalidate existing component edge")
	}
	graph := constraints.RelationComponentGraph()
	if len(graph.Components) != 2 || !reflect.DeepEqual(graph.Edges, [][2]int{{0, 1}}) {
		t.Fatalf("parallel-edge condensation = %#v", graph)
	}
}
